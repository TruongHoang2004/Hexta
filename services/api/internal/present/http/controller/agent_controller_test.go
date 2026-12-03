package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/common"
	applog "github.com/TruongHoang2004/Hexta/services/api/common/log"
	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
)

// TestAgentsHTTPContract covers the read-only agent, team and inbox endpoints (200 for members, 400 for a malformed
// tenant ID, 401 without an actor, 403 for outsiders and suspended tenants) and that a reply-mode change moves the
// bot agent and the default inbox's first agent in step.
func TestAgentsHTTPContract(t *testing.T) {
	previous := config.AppConfig
	if config.AppConfig == nil {
		config.AppConfig = &config.Config{}
	}
	applog.GetLogger()
	t.Cleanup(func() { config.AppConfig = previous })
	db := testutil.Database(t)
	ctx := context.Background()
	owner, member, outsider := uuid.NewString(), uuid.NewString(), uuid.NewString()
	tenants := repository.NewTenantDBRepository(db)
	tenant, err := tenants.CreateTenant(ctx, &model.Tenant{ID: uuid.NewString(), Name: "HTTP", Slug: uuid.NewString(), Plan: model.PlanFree, Status: model.TenantStatusActive, OwnerID: owner}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: tenant.ID, UserID: member, Role: model.RoleMember}); err != nil {
		t.Fatal(err)
	}
	suspended, err := tenants.CreateTenant(ctx, &model.Tenant{ID: uuid.NewString(), Name: "Suspended", Slug: uuid.NewString(), Plan: model.PlanFree, Status: model.TenantStatusSuspended, OwnerID: owner}, owner)
	if err != nil {
		t.Fatal(err)
	}

	ctrl := NewAgentController(validator.New(), service.NewAgentService(repository.NewAgentRepository(db)), service.NewReplySettingsService(repository.NewMessagingRepository(db)))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(common.SetAuthInfo(c.Request.Context(), &types.AuthInfo{UserID: c.GetHeader("Test-Actor")}))
	})
	g := router.Group("/tenants/:tenantID")
	g.GET("/agents", ctrl.ListAgents)
	g.GET("/teams", ctrl.ListTeams)
	g.GET("/inboxes", ctrl.ListInboxes)
	call := func(tenantID, path, actor string, status int, into any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/tenants/"+tenantID+path, nil)
		req.Header.Set("Test-Actor", actor)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("GET %s got %d, want %d: %s", path, res.Code, status, res.Body.String())
		}
		if into != nil {
			if err := json.Unmarshal(res.Body.Bytes(), &struct {
				Data any `json:"data"`
			}{Data: into}); err != nil {
				t.Fatal(err)
			}
		}
	}

	for _, path := range []string{"/agents", "/teams", "/inboxes"} {
		call("not-a-uuid", path, member, http.StatusBadRequest, nil)
		call(tenant.ID, path, "", http.StatusUnauthorized, nil)
		call(tenant.ID, path, outsider, http.StatusForbidden, nil)
		call(suspended.ID, path, owner, http.StatusForbidden, nil)
	}

	var agents dto.AgentsResponse
	call(tenant.ID, "/agents", member, http.StatusOK, &agents)
	if len(agents.Items) != 3 || agents.Items[0].Type != types.AgentTypeBot || agents.Items[0].BotID == nil || agents.Items[0].MemberID != nil ||
		agents.Items[0].Status != types.AgentStatusDisabled {
		t.Fatalf("a new tenant has a disabled bot agent first, then its members: %+v", agents.Items)
	}
	bot := agents.Items[0].ID
	humans := map[string]string{}
	for _, agent := range agents.Items[1:] {
		if agent.Type != types.AgentTypeHuman || agent.MemberID == nil || agent.BotID != nil || agent.Status != types.AgentStatusActive {
			t.Fatalf("members are active human agents: %+v", agent)
		}
		humans[*agent.MemberID] = agent.ID
	}
	if humans[owner] == "" || humans[member] == "" {
		t.Fatalf("every member has an agent: %+v", humans)
	}
	var teams dto.TeamsResponse
	call(tenant.ID, "/teams", member, http.StatusOK, &teams)
	if len(teams.Items) != 1 || teams.Items[0].Name != types.DefaultTeamName || !teams.Items[0].IsDefault || len(teams.Items[0].AgentIDs) != 2 {
		t.Fatalf("one default Sales team holds both members: %+v", teams.Items)
	}
	inbox := func() dto.Inbox {
		t.Helper()
		var inboxes dto.InboxesResponse
		call(tenant.ID, "/inboxes", owner, http.StatusOK, &inboxes)
		if len(inboxes.Items) != 1 || !inboxes.Items[0].IsDefault || inboxes.Items[0].FallbackTeamID != teams.Items[0].ID || inboxes.Items[0].ConnectionIDs == nil {
			t.Fatalf("one default inbox falls back to Sales: %+v", inboxes.Items)
		}
		return inboxes.Items[0]
	}
	if first := inbox().FirstAgentID; first != nil {
		t.Fatalf("reply mode off routes straight to the team: %v", *first)
	}

	// Reply-mode changes move the bot agent and the inbox's first agent in the same transaction.
	replies := service.NewReplySettingsService(repository.NewMessagingRepository(db))
	version := int64(0)
	for _, step := range []struct {
		mode, status, policy string
		first                bool
	}{
		{types.ReplyModeSuggest, types.AgentStatusActive, types.ReviewPolicyRequired, true},
		{types.ReplyModeAutoSend, types.AgentStatusActive, types.ReviewPolicyNone, true},
		{types.ReplyModeOff, types.AgentStatusDisabled, types.ReviewPolicyRequired, false},
	} {
		view, err := replies.Update(ctx, tenant.ID, owner, types.ReplySettingsUpdate{Mode: step.mode, ExpectedVersion: version})
		if err != nil {
			t.Fatal(err)
		}
		version = view.Version
		testutil.RequireAgentFoundation(t, db)
		call(tenant.ID, "/agents", member, http.StatusOK, &agents)
		if agents.Items[0].ID != bot || agents.Items[0].Status != step.status || agents.Items[0].ReviewPolicy != step.policy {
			t.Fatalf("%s: bot agent %+v", step.mode, agents.Items[0])
		}
		first := inbox().FirstAgentID
		if step.first != (first != nil && *first == bot) || (!step.first && first != nil) {
			t.Fatalf("%s: inbox first agent %v", step.mode, first)
		}
	}
	// A member cannot change the mode, and the failed change leaves the bot agent alone.
	if _, err := replies.Update(ctx, tenant.ID, member, types.ReplySettingsUpdate{Mode: types.ReplyModeSuggest, ExpectedVersion: version}); err == nil {
		t.Fatal("a member must not change the reply mode")
	}
	call(tenant.ID, "/agents", member, http.StatusOK, &agents)
	if agents.Items[0].Status != types.AgentStatusDisabled {
		t.Fatalf("a rejected change must not enable the bot agent: %+v", agents.Items[0])
	}
}

// TestInboxUpdateHTTPContract covers PUT /inboxes/{id} (agent conversation P4): owner only, validation before the
// service, the default inbox only, a fallback team of the tenant, and that the inbox and the reply-mode facade read and
// write the same state (bot settings <-> reply mode, version, auto_send_answers cleared outside auto_send).
func TestInboxUpdateHTTPContract(t *testing.T) {
	previous := config.AppConfig
	if config.AppConfig == nil {
		config.AppConfig = &config.Config{}
	}
	applog.GetLogger()
	t.Cleanup(func() { config.AppConfig = previous })
	db := testutil.Database(t)
	ctx := context.Background()
	owner, member := uuid.NewString(), uuid.NewString()
	tenants := repository.NewTenantDBRepository(db)
	tenant, err := tenants.CreateTenant(ctx, &model.Tenant{ID: uuid.NewString(), Name: "HTTP", Slug: uuid.NewString(), Plan: model.PlanFree, Status: model.TenantStatusActive, OwnerID: owner}, owner)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: tenant.ID, UserID: member, Role: model.RoleMember}); err != nil {
		t.Fatal(err)
	}
	other, err := tenants.CreateTenant(ctx, &model.Tenant{ID: uuid.NewString(), Name: "Other", Slug: uuid.NewString(), Plan: model.PlanFree, Status: model.TenantStatusActive, OwnerID: owner}, owner)
	if err != nil {
		t.Fatal(err)
	}
	replies := service.NewReplySettingsService(repository.NewMessagingRepository(db))
	agentService := service.NewAgentService(repository.NewAgentRepository(db))
	ctrl := NewAgentController(validator.New(), agentService, replies)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(common.SetAuthInfo(c.Request.Context(), &types.AuthInfo{UserID: c.GetHeader("Test-Actor")}))
	})
	router.PUT("/tenants/:tenantID/inboxes/:id", ctrl.UpdateInbox)
	inboxes, err := agentService.Inboxes(ctx, tenant.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	teams, err := agentService.Teams(ctx, tenant.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	otherTeams, err := agentService.Teams(ctx, other.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	inbox, team := inboxes[0].ID, teams[0].ID
	put := func(id, actor, body string, status int) dto.InboxSettingsResponse {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/tenants/"+tenant.ID+"/inboxes/"+id, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Test-Actor", actor)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("PUT %s got %d, want %d: %s", body, res.Code, status, res.Body.String())
		}
		var envelope struct {
			Data dto.InboxSettingsResponse `json:"data"`
		}
		if status == http.StatusOK {
			if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
		}
		return envelope.Data
	}
	body := func(bot, review bool, team string) string {
		raw, _ := json.Marshal(map[string]any{"bot_enabled": bot, "review_required": review, "fallback_team_id": team})
		return string(raw)
	}

	put("not-a-uuid", owner, body(true, true, team), http.StatusBadRequest)
	put(inbox, owner, `{"bot_enabled":true,"fallback_team_id":"`+team+`"}`, http.StatusBadRequest)
	put(inbox, owner, `{"bot_enabled":true,"review_required":true}`, http.StatusBadRequest)
	put(inbox, owner, `not json`, http.StatusBadRequest)
	put(inbox, owner, body(true, true, "not-a-uuid"), http.StatusBadRequest)
	put(inbox, owner, body(true, true, otherTeams[0].ID), http.StatusBadRequest)
	put(inbox, "", body(true, true, team), http.StatusUnauthorized)
	put(inbox, member, body(true, true, team), http.StatusForbidden)
	put(uuid.NewString(), owner, body(true, true, team), http.StatusNotFound)
	if view, err := replies.Get(ctx, tenant.ID, owner); err != nil || view.Mode != types.ReplyModeOff || view.Version != 0 {
		t.Fatalf("rejected changes must leave the mode alone: %+v %v", view, err)
	}

	// A second, non-default inbox cannot be changed while one bot serves one inbox.
	extra := uuid.NewString()
	if err := db.Exec(`INSERT INTO inboxes (id, tenant_id, name, is_default, fallback_team_id, created_at, updated_at) VALUES (?, ?, 'Extra', false, ?, now(), now())`, extra, tenant.ID, team).Error; err != nil {
		t.Fatal(err)
	}
	put(extra, owner, body(true, true, team), http.StatusConflict)

	for i, step := range []struct {
		bot, review    bool
		mode           string
		wantReview     bool
		version        int64
		firstIsBotSlot bool
	}{
		{true, true, types.ReplyModeSuggest, true, 1, true},
		{true, false, types.ReplyModeAutoSend, false, 2, true},
		{true, false, types.ReplyModeAutoSend, false, 2, true}, // unchanged: no new version
		{false, false, types.ReplyModeOff, true, 3, false},     // bot off resets review to required
	} {
		got := put(inbox, owner, body(step.bot, step.review, team), http.StatusOK)
		if got.BotEnabled != step.bot || got.ReviewRequired != step.wantReview || got.Inbox.ID != inbox || got.Inbox.FallbackTeamID != team ||
			(got.Inbox.FirstAgentID != nil) != step.firstIsBotSlot {
			t.Fatalf("step %d: unexpected inbox %+v", i, got)
		}
		view, err := replies.Get(ctx, tenant.ID, member)
		if err != nil || view.Mode != step.mode || view.Version != step.version || !view.Configured {
			t.Fatalf("step %d: the reply-mode facade must read the inbox rule: %+v %v", i, view, err)
		}
		testutil.RequireAgentFoundation(t, db)
	}

	// The facade writes the same state the inbox endpoint reads.
	if _, err := replies.Update(ctx, tenant.ID, owner, types.ReplySettingsUpdate{Mode: types.ReplyModeSuggest, ExpectedVersion: 3}); err != nil {
		t.Fatal(err)
	}
	refreshed, err := agentService.Inboxes(ctx, tenant.ID, owner)
	if err != nil || refreshed[0].FirstAgentID == "" {
		t.Fatalf("suggest puts the bot first on the default inbox: %+v %v", refreshed, err)
	}
}

package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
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
	// EPIC-013 R2: the team also names its members by user ID.
	if members := teams.Items[0].MemberIDs; len(members) != 2 || !slices.Contains(members, owner) || !slices.Contains(members, member) {
		t.Fatalf("the default team's member_ids are both members: %+v", teams.Items[0])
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

// TestInboxAndBotHTTPContract covers the owner endpoints for bots and inboxes (agent conversation P7b, replacing the P4
// PUT /inboxes/{id} body): owner only, validation before the service, tenant-scoped bots and teams, and that the
// default inbox's bot is what the reply-mode facade reads (version, auto_send_answers cleared outside auto_send).
func TestInboxAndBotHTTPContract(t *testing.T) {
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
	group := router.Group("/tenants/:tenantID")
	group.POST("/inboxes", ctrl.CreateInbox)
	group.PUT("/inboxes/:id", ctrl.UpdateInbox)
	group.PUT("/inboxes/:id/connections/:connectionID", ctrl.MoveConnection)
	group.GET("/bots", ctrl.ListBots)
	group.POST("/bots", ctrl.CreateBot)
	group.PUT("/bots/:id", ctrl.UpdateBot)
	inboxes, err := agentService.Inboxes(ctx, tenant.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	teams, err := agentService.Teams(ctx, tenant.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	otherBots, err := agentService.Bots(ctx, other.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	otherTeams, err := agentService.Teams(ctx, other.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	inbox, team := inboxes[0].ID, teams[0].ID
	call := func(method, path, actor, body string, status int, out any) {
		t.Helper()
		req := httptest.NewRequest(method, "/tenants/"+tenant.ID+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Test-Actor", actor)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s %s got %d, want %d: %s", method, path, body, res.Code, status, res.Body.String())
		}
		if out != nil {
			var envelope struct {
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil || json.Unmarshal(envelope.Data, out) != nil {
				t.Fatalf("decode %s: %s", path, res.Body.String())
			}
		}
	}
	inboxBody := func(bot, team string, minutes int) string {
		raw, _ := json.Marshal(map[string]any{"name": "Default", "bot_id": bot, "fallback_team_id": team, "turn_inactivity_minutes": minutes})
		return string(raw)
	}
	var bots dto.BotsResponse
	call(http.MethodGet, "/bots", member, "", http.StatusOK, &bots)
	if len(bots.Items) != 1 || !bots.Items[0].IsDefault || bots.Items[0].Enabled || len(bots.Items[0].InboxIDs) != 0 {
		t.Fatalf("a new tenant has its default bot, disabled and on no inbox (reply mode off): %+v", bots)
	}
	defaultBot := bots.Items[0].ID

	// Validation, identity and tenant scope.
	call(http.MethodPut, "/inboxes/not-a-uuid", owner, inboxBody("", team, 0), http.StatusBadRequest, nil)
	call(http.MethodPut, "/inboxes/"+inbox, owner, `not json`, http.StatusBadRequest, nil)
	call(http.MethodPut, "/inboxes/"+inbox, owner, `{"fallback_team_id":"`+team+`"}`, http.StatusBadRequest, nil)
	call(http.MethodPut, "/inboxes/"+inbox, owner, `{"name":"Default"}`, http.StatusBadRequest, nil)
	call(http.MethodPut, "/inboxes/"+inbox, owner, inboxBody("not-a-uuid", team, 0), http.StatusBadRequest, nil)
	call(http.MethodPut, "/inboxes/"+inbox, owner, inboxBody("", team, 30), http.StatusBadRequest, nil)
	call(http.MethodPut, "/inboxes/"+inbox, owner, inboxBody("", otherTeams[0].ID, 0), http.StatusBadRequest, nil)
	call(http.MethodPut, "/inboxes/"+inbox, owner, inboxBody(otherBots[0].ID, team, 0), http.StatusBadRequest, nil)
	call(http.MethodPut, "/inboxes/"+inbox, "", inboxBody("", team, 0), http.StatusUnauthorized, nil)
	call(http.MethodPut, "/inboxes/"+inbox, member, inboxBody("", team, 0), http.StatusForbidden, nil)
	call(http.MethodPut, "/inboxes/"+uuid.NewString(), owner, inboxBody("", team, 0), http.StatusNotFound, nil)
	call(http.MethodPost, "/bots", owner, `{"name":"x","brain":"llm","enabled":true,"review_required":true}`, http.StatusBadRequest, nil)
	call(http.MethodPost, "/bots", owner, `{"name":"x","brain":"ai"}`, http.StatusBadRequest, nil)
	call(http.MethodPost, "/bots", member, `{"name":"x","brain":"ai","enabled":true,"review_required":true}`, http.StatusForbidden, nil)
	call(http.MethodPut, "/bots/"+otherBots[0].ID, owner, `{"name":"x","enabled":true,"review_required":true}`, http.StatusNotFound, nil)
	call(http.MethodPut, "/inboxes/"+inbox+"/connections/"+uuid.NewString(), owner, "", http.StatusNotFound, nil)
	if view, err := replies.Get(ctx, tenant.ID, owner); err != nil || view.Mode != types.ReplyModeOff || view.Version != 0 {
		t.Fatalf("rejected changes must leave the mode alone: %+v %v", view, err)
	}

	// The default inbox's bot is the reply mode.
	var bot dto.Bot
	call(http.MethodPut, "/bots/"+defaultBot, owner, `{"name":"Bot","enabled":true,"review_required":true}`, http.StatusOK, &bot)
	if !bot.Enabled || !bot.ReviewRequired {
		t.Fatalf("bot update: %+v", bot)
	}
	if view, _ := replies.Get(ctx, tenant.ID, owner); view.Mode != types.ReplyModeOff || view.Version != 0 {
		t.Fatalf("an enabled bot on no inbox leaves the mode off: %+v", view)
	}
	var settings dto.InboxSettingsResponse
	call(http.MethodPut, "/inboxes/"+inbox, owner, inboxBody(defaultBot, team, 120), http.StatusOK, &settings)
	if !settings.BotEnabled || !settings.ReviewRequired || settings.Inbox.FirstAgentID == nil || *settings.Inbox.FirstAgentID != bot.AgentID ||
		settings.Inbox.TurnInactivityMinutes != 120 {
		t.Fatalf("inbox with the default bot: %+v", settings)
	}
	if view, _ := replies.Get(ctx, tenant.ID, member); view.Mode != types.ReplyModeSuggest || view.Version != 1 {
		t.Fatalf("suggest: %+v", view)
	}
	call(http.MethodPut, "/bots/"+defaultBot, owner, `{"name":"Bot","enabled":true,"review_required":false}`, http.StatusOK, &bot)
	if view, _ := replies.Get(ctx, tenant.ID, member); view.Mode != types.ReplyModeAutoSend || view.Version != 2 {
		t.Fatalf("auto_send: %+v", view)
	}
	call(http.MethodPut, "/bots/"+defaultBot, owner, `{"name":"Bot","enabled":true,"review_required":false}`, http.StatusOK, &bot)
	if view, _ := replies.Get(ctx, tenant.ID, member); view.Version != 2 {
		t.Fatalf("unchanged: no new version: %+v", view)
	}

	// A second bot and a second inbox.
	var second dto.Bot
	call(http.MethodPost, "/bots", owner, `{"name":"Shop 2","brain":"script","enabled":true,"review_required":true}`, http.StatusOK, &second)
	if second.IsDefault || second.Brain != "script" || second.AgentID == "" {
		t.Fatalf("created bot: %+v", second)
	}
	var created dto.InboxSettingsResponse
	call(http.MethodPost, "/inboxes", owner, `{"name":"Shop 2","bot_id":"`+second.ID+`","fallback_team_id":"`+team+`"}`, http.StatusOK, &created)
	if created.Inbox.IsDefault || created.Inbox.TurnInactivityMinutes != 1440 || created.Inbox.FirstAgentID == nil || *created.Inbox.FirstAgentID != second.AgentID {
		t.Fatalf("created inbox: %+v", created)
	}
	call(http.MethodGet, "/bots", member, "", http.StatusOK, &bots)
	if len(bots.Items) != 2 || bots.Items[1].ID != second.ID || len(bots.Items[1].InboxIDs) != 1 || bots.Items[1].InboxIDs[0] != created.Inbox.ID {
		t.Fatalf("bot list: %+v", bots)
	}
	// No bot on the default inbox: off, the opt-in cleared.
	call(http.MethodPut, "/inboxes/"+inbox, owner, inboxBody("", team, 120), http.StatusOK, &settings)
	if settings.BotEnabled || settings.Inbox.FirstAgentID != nil {
		t.Fatalf("no bot: %+v", settings)
	}
	if view, _ := replies.Get(ctx, tenant.ID, member); view.Mode != types.ReplyModeOff || view.Version != 3 || view.AutoSendAnswers {
		t.Fatalf("off: %+v", view)
	}
	testutil.RequireAgentFoundation(t, db)
}

package controller

import (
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

	ctrl := NewAgentController(validator.New(), service.NewAgentService(repository.NewAgentRepository(db)))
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

package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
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
	"gorm.io/gorm"
)

type agentHTTP struct {
	t      *testing.T
	router *gin.Engine
}

func newAgentHTTP(t *testing.T, db *gorm.DB) agentHTTP {
	t.Helper()
	previous := config.AppConfig
	if config.AppConfig == nil {
		config.AppConfig = &config.Config{}
	}
	applog.GetLogger()
	t.Cleanup(func() { config.AppConfig = previous })
	ctrl := NewAgentController(validator.New(), service.NewAgentService(repository.NewAgentRepository(db)), service.NewAgentSettingsService(repository.NewMessagingRepository(db)))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(common.SetAuthInfo(c.Request.Context(), &types.AuthInfo{UserID: c.GetHeader("Test-Actor")}))
	})
	g := router.Group("/tenants/:tenantID")
	g.GET("/agents", ctrl.ListAgents)
	g.POST("/agents", ctrl.CreateAgent)
	g.PUT("/agents/:id", ctrl.UpdateAgent)
	g.PUT("/connections/:id/agent", ctrl.SetConnectionAgent)
	g.GET("/teams", ctrl.ListTeams)
	g.GET("/bots", ctrl.ListBots)
	g.PUT("/bots/:id", ctrl.UpdateBot)
	return agentHTTP{t: t, router: router}
}

func (h agentHTTP) call(method, tenantID, path, actor, body string, status int, into any) {
	h.t.Helper()
	req := httptest.NewRequest(method, "/tenants/"+tenantID+path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Test-Actor", actor)
	res := httptest.NewRecorder()
	h.router.ServeHTTP(res, req)
	if res.Code != status {
		h.t.Fatalf("%s %s got %d, want %d: %s", method, path, res.Code, status, res.Body.String())
	}
	if into != nil {
		if err := json.Unmarshal(res.Body.Bytes(), &struct {
			Data any `json:"data"`
		}{Data: into}); err != nil {
			h.t.Fatal(err)
		}
	}
}

func agentTenant(t *testing.T, db *gorm.DB, status, owner string, members ...string) string {
	t.Helper()
	ctx := context.Background()
	tenants := repository.NewTenantDBRepository(db)
	tenant, err := tenants.CreateTenant(ctx, &model.Tenant{ID: uuid.NewString(), Name: "HTTP", Slug: uuid.NewString(), Plan: model.PlanFree, Status: status, OwnerID: owner}, owner)
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range members {
		if _, err := tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: tenant.ID, UserID: member, Role: model.RoleMember}); err != nil {
			t.Fatal(err)
		}
	}
	return tenant.ID
}

// TestAgentsHTTPContract covers the read-only agent, team and bot endpoints (200 for members, 400 for a malformed
// tenant ID, 401 without an actor, 403 for outsiders and suspended tenants) and the agents of a new tenant (E10): a
// team agent of the default team as the default agent, a disabled default bot agent, and one human agent per member.
func TestAgentsHTTPContract(t *testing.T) {
	db := testutil.Database(t)
	owner, member, outsider := uuid.NewString(), uuid.NewString(), uuid.NewString()
	tenant := agentTenant(t, db, model.TenantStatusActive, owner, member)
	suspended := agentTenant(t, db, model.TenantStatusSuspended, owner)
	h := newAgentHTTP(t, db)

	for _, path := range []string{"/agents", "/teams", "/bots"} {
		h.call(http.MethodGet, "not-a-uuid", path, member, "", http.StatusBadRequest, nil)
		h.call(http.MethodGet, tenant, path, "", "", http.StatusUnauthorized, nil)
		h.call(http.MethodGet, tenant, path, outsider, "", http.StatusForbidden, nil)
		h.call(http.MethodGet, suspended, path, owner, "", http.StatusForbidden, nil)
	}

	var teams dto.TeamsResponse
	h.call(http.MethodGet, tenant, "/teams", member, "", http.StatusOK, &teams)
	if len(teams.Items) != 1 || teams.Items[0].Name != types.DefaultTeamName || !teams.Items[0].IsDefault || len(teams.Items[0].AgentIDs) != 2 {
		t.Fatalf("one default Sales team holds both members: %+v", teams.Items)
	}
	if members := teams.Items[0].MemberIDs; len(members) != 2 || !slices.Contains(members, owner) || !slices.Contains(members, member) {
		t.Fatalf("the default team's member_ids are both members: %+v", teams.Items[0])
	}
	var agents dto.AgentsResponse
	h.call(http.MethodGet, tenant, "/agents", member, "", http.StatusOK, &agents)
	if len(agents.Items) != 4 || agents.Items[0].Type != types.AgentTypeBot || agents.Items[0].BotID == nil || agents.Items[0].MemberID != nil ||
		agents.Items[0].Status != types.AgentStatusDisabled || agents.Items[0].IsDefault || agents.Items[0].Name != types.DefaultBotName {
		t.Fatalf("a new tenant has a disabled bot agent first: %+v", agents.Items)
	}
	humans, defaults := map[string]string{}, 0
	for _, agent := range agents.Items[1:] {
		switch agent.Type {
		case types.AgentTypeHuman:
			if agent.MemberID == nil || agent.BotID != nil || agent.Status != types.AgentStatusActive {
				t.Fatalf("members are active human agents: %+v", agent)
			}
			humans[*agent.MemberID] = agent.ID
		case types.AgentTypeTeam:
			if !agent.IsDefault || agent.Kind != types.AgentKindTeam || agent.TeamID != teams.Items[0].ID || agent.SessionInactivityMinutes != types.InactivityDefault ||
				agent.ConnectionIDs == nil {
				t.Fatalf("the default agent is a team agent of the default team: %+v", agent)
			}
			defaults++
		default:
			t.Fatalf("unexpected agent %+v", agent)
		}
	}
	if humans[owner] == "" || humans[member] == "" || defaults != 1 {
		t.Fatalf("every member has an agent and one team agent is the default: %+v", agents.Items)
	}
}

// TestAgentSettingsHTTPContract covers the owner's routing settings: validation before the service, owner only,
// tenant-scoped teams, agents and connections, the default flag, and a connection's agent.
func TestAgentSettingsHTTPContract(t *testing.T) {
	db := testutil.Database(t)
	ctx := context.Background()
	owner, member := uuid.NewString(), uuid.NewString()
	tenant := agentTenant(t, db, model.TenantStatusActive, owner, member)
	other := agentTenant(t, db, model.TenantStatusActive, owner)
	h := newAgentHTTP(t, db)
	agentService := service.NewAgentService(repository.NewAgentRepository(db))
	teams, err := agentService.Teams(ctx, tenant, owner)
	if err != nil {
		t.Fatal(err)
	}
	otherTeams, err := agentService.Teams(ctx, other, owner)
	if err != nil {
		t.Fatal(err)
	}
	team := teams[0].ID
	body := func(value any) string {
		raw, _ := json.Marshal(value)
		return string(raw)
	}
	botBody := map[string]any{"kind": "ai", "name": "Shop AI", "team_id": team, "enabled": true, "review_required": true}

	h.call(http.MethodPost, tenant, "/agents", owner, `{"kind":"script","name":"x","team_id":"`+team+`"}`, http.StatusBadRequest, nil)
	h.call(http.MethodPost, tenant, "/agents", owner, `{"kind":"ai","name":"x"}`, http.StatusBadRequest, nil)
	h.call(http.MethodPost, tenant, "/agents", owner, `{"kind":"ai","name":"x","team_id":"`+team+`","session_inactivity_minutes":30}`, http.StatusBadRequest, nil)
	h.call(http.MethodPost, tenant, "/agents", owner, body(map[string]any{"kind": "team", "name": "x", "team_id": otherTeams[0].ID}), http.StatusBadRequest, nil)
	h.call(http.MethodPost, tenant, "/agents", member, body(botBody), http.StatusForbidden, nil)
	h.call(http.MethodPost, tenant, "/agents", "", body(botBody), http.StatusUnauthorized, nil)
	var bot dto.Agent
	h.call(http.MethodPost, tenant, "/agents", owner, body(botBody), http.StatusOK, &bot)
	if bot.Type != types.AgentTypeBot || bot.Kind != types.BotKindAI || bot.BotID == nil || bot.Name != "Shop AI" || bot.Status != types.AgentStatusActive ||
		bot.ReviewPolicy != types.ReviewPolicyRequired || bot.IsDefault || bot.TeamID != team {
		t.Fatalf("create bot agent: %+v", bot)
	}
	var bots dto.BotsResponse
	h.call(http.MethodGet, tenant, "/bots", member, "", http.StatusOK, &bots)
	if len(bots.Items) != 2 || bots.Items[1].AgentID != bot.ID || bots.Items[1].Brain != types.BotBrainAI || !bots.Items[1].Enabled || !bots.Items[1].ReviewRequired {
		t.Fatalf("the bot list holds the new AI bot: %+v", bots.Items)
	}

	// Update: owner only, kind fixed, the default flag moves but cannot be cleared.
	update := map[string]any{"name": "Shop AI 2", "team_id": team, "enabled": true, "review_required": false, "session_inactivity_minutes": 120, "is_default": true}
	h.call(http.MethodPut, tenant, "/agents/"+bot.ID, member, body(update), http.StatusForbidden, nil)
	h.call(http.MethodPut, tenant, "/agents/not-a-uuid", owner, body(update), http.StatusBadRequest, nil)
	h.call(http.MethodPut, tenant, "/agents/"+uuid.NewString(), owner, body(update), http.StatusNotFound, nil)
	h.call(http.MethodPut, other, "/agents/"+bot.ID, owner, body(map[string]any{"name": "x", "team_id": otherTeams[0].ID}), http.StatusNotFound, nil)
	var updated dto.Agent
	h.call(http.MethodPut, tenant, "/agents/"+bot.ID, owner, body(update), http.StatusOK, &updated)
	if updated.Name != "Shop AI 2" || !updated.IsDefault || updated.ReviewPolicy != types.ReviewPolicyNone || updated.SessionInactivityMinutes != 120 {
		t.Fatalf("update bot agent: %+v", updated)
	}
	update["is_default"] = false
	h.call(http.MethodPut, tenant, "/agents/"+bot.ID, owner, body(update), http.StatusBadRequest, nil)
	var agents dto.AgentsResponse
	h.call(http.MethodGet, tenant, "/agents", member, "", http.StatusOK, &agents)
	defaults, human := 0, ""
	for _, agent := range agents.Items {
		if agent.IsDefault {
			defaults++
		}
		if agent.Type == types.AgentTypeHuman {
			human = agent.ID
		}
	}
	if defaults != 1 {
		t.Fatalf("exactly one default agent: %+v", agents.Items)
	}
	h.call(http.MethodPut, tenant, "/agents/"+human, owner, body(update), http.StatusNotFound, nil)
	// The bot follows the agent's name.
	h.call(http.MethodGet, tenant, "/bots", member, "", http.StatusOK, &bots)
	if bots.Items[1].Name != "Shop AI 2" || bots.Items[1].ReviewRequired {
		t.Fatalf("the bot follows its agent: %+v", bots.Items[1])
	}
	h.call(http.MethodPut, tenant, "/bots/"+*bot.BotID, owner, `{"name":"Shop AI 3","enabled":true,"review_required":false,"auto_send_answers":true}`, http.StatusOK, nil)
	h.call(http.MethodPut, tenant, "/bots/"+*bot.BotID, owner, `{"name":"x","enabled":true,"review_required":true,"auto_send_answers":true}`, http.StatusBadRequest, nil)

	// A connection's agent: owner only, a routing agent of the tenant, an existing connection.
	connection := uuid.NewString()
	channels := repository.NewChannelRepository(db)
	if err := channels.Within(ctx, func(r repository.ChannelStore) *apperrors.Error {
		return r.InsertConnection(ctx, types.ChannelConnection{ID: connection, TenantID: tenant, Platform: types.ChannelPlatformFacebook, AccountID: "page-" + connection,
			AccountName: "Page", Status: types.ChannelStatusActive, Version: 1, Enabled: true, UpdatedAt: time.Now().UTC()})
	}); err != nil {
		t.Fatal(err)
	}
	var queue dto.Agent
	h.call(http.MethodPost, tenant, "/agents", owner, body(map[string]any{"kind": "team", "name": "Queue", "team_id": team}), http.StatusOK, &queue)
	h.call(http.MethodPut, tenant, "/connections/"+connection+"/agent", member, `{"agent_id":"`+queue.ID+`"}`, http.StatusForbidden, nil)
	h.call(http.MethodPut, tenant, "/connections/"+connection+"/agent", owner, `{"agent_id":"x"}`, http.StatusBadRequest, nil)
	h.call(http.MethodPut, tenant, "/connections/"+connection+"/agent", owner, `{"agent_id":"`+human+`"}`, http.StatusBadRequest, nil)
	h.call(http.MethodPut, tenant, "/connections/"+uuid.NewString()+"/agent", owner, `{"agent_id":"`+queue.ID+`"}`, http.StatusNotFound, nil)
	h.call(http.MethodPut, other, "/connections/"+connection+"/agent", owner, `{"agent_id":"`+queue.ID+`"}`, http.StatusBadRequest, nil)
	var routed dto.Agent
	h.call(http.MethodPut, tenant, "/connections/"+connection+"/agent", owner, `{"agent_id":"`+queue.ID+`"}`, http.StatusOK, &routed)
	if routed.ID != queue.ID {
		t.Fatalf("connection agent: %+v", routed)
	}
	h.call(http.MethodGet, tenant, "/agents", member, "", http.StatusOK, &agents)
	for _, agent := range agents.Items {
		want := 0
		if agent.ID == queue.ID {
			want = 1
		}
		if len(agent.ConnectionIDs) != want {
			t.Fatalf("agent %s lists connections %v", agent.Name, agent.ConnectionIDs)
		}
	}
	testutil.RequireAgentFoundation(t, db)
}

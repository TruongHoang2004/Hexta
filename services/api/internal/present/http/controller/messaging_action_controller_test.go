package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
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

// The agent action endpoints (P5): request validation and the 409 TURN_VERSION_CONFLICT body carrying the current
// turn in its transport shape.
func TestTurnActionHTTPContract(t *testing.T) {
	previous := config.AppConfig
	if previous == nil {
		config.AppConfig = &config.Config{}
	}
	applog.GetLogger()
	t.Cleanup(func() { config.AppConfig = previous })
	ctx := context.Background()
	db := testutil.Database(t)
	tenant := uuid.NewString()
	tenants := repository.NewTenantDBRepository(db)
	if _, err := tenants.CreateTenant(ctx, &model.Tenant{ID: tenant, Name: "Inbox", Slug: tenant, OwnerID: "owner", Status: model.TenantStatusActive}, "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err := tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: tenant, UserID: "sale", Role: model.RoleMember}); err != nil {
		t.Fatal(err)
	}
	var agents []struct{ ID, MemberID string }
	if err := db.Raw(`SELECT id, member_id FROM agents WHERE tenant_id = ? AND type = 'human'`, tenant).Scan(&agents).Error; err != nil {
		t.Fatal(err)
	}
	agentOf := map[string]string{}
	for _, row := range agents {
		agentOf[row.MemberID] = row.ID
	}
	var team string
	if err := db.Raw(`SELECT id FROM teams WHERE tenant_id = ? AND is_default`, tenant).Scan(&team).Error; err != nil || team == "" || agentOf["sale"] == "" {
		t.Fatalf("setup: agent foundation %v %q %v", agentOf, team, err)
	}

	store := repository.NewMessagingRepository(db)
	commands := service.NewMessagingCommandService(store)
	ctrl := NewMessagingCommandController(validator.New(), commands)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(common.SetAuthInfo(c.Request.Context(), &types.AuthInfo{UserID: c.GetHeader("Test-Actor")}))
	})
	group := router.Group("/tenants/:tenantID")
	group.POST("/turns/:id/actions/send", ctrl.ActionSend)
	group.POST("/turns/:id/actions/transfer", ctrl.ActionTransfer)
	group.POST("/turns/:id/actions/resolve", ctrl.ActionResolve)
	request := func(path, actor, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest("POST", "/tenants/"+tenant+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Test-Actor", actor)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", path, body, res.Code, status, res.Body.String())
		}
		return res.Body.Bytes()
	}

	message, err := commands.Inbound(ctx, tenant, "sale", types.MessagingInbound{ExternalKey: "customer-1", DisplayName: "Customer", Body: "Hello", RequestKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	turn := "/turns/" + message.TurnID + "/actions/"

	// Transport validation.
	for _, body := range []string{
		`{`,
		`{"to_agent_id":"` + agentOf["sale"] + `"}`,
		`{"expected_turn_version":1}`,
		`{"expected_turn_version":1,"to_agent_id":"` + agentOf["sale"] + `","to_team_id":"` + team + `"}`,
		`{"expected_turn_version":1,"to_agent_id":"not-a-uuid"}`,
		`{"expected_turn_version":1,"to_agent_id":"` + agentOf["sale"] + `","reason":"staff_handoff"}`,
		`{"expected_turn_version":1,"to_team_id":"` + team + `","reason":"bored"}`,
	} {
		request(turn+"transfer", "sale", body, 400)
	}
	request(turn+"resolve", "sale", `{}`, 400)
	request(turn+"send", "sale", `{"expected_turn_version":1,"client_message_id":"x","text":"Hi"}`, 400)
	request(turn+"send", "sale", `{"expected_turn_version":1,"client_message_id":"`+uuid.NewString()+`","text":"`+strings.Repeat("a", 2001)+`"}`, 400)
	request(turn+"transfer", "", `{"expected_turn_version":1,"to_team_id":"`+team+`"}`, 401)

	// A stale version: 409 TURN_VERSION_CONFLICT whose data is the current turn as a DTO.
	body := request(turn+"transfer", "sale", `{"expected_turn_version":7,"to_agent_id":"`+agentOf["sale"]+`"}`, 409)
	var conflict dto.TurnVersionConflict
	if err := json.Unmarshal(body, &conflict); err != nil {
		t.Fatal(err)
	}
	if conflict.Code != types.TurnVersionConflictCode || conflict.HTTPStatus != 409 || conflict.Data.ID != message.TurnID || conflict.Data.Version != 1 || conflict.Data.HandlingState != "WAITING_STAFF" {
		t.Fatalf("bad conflict body: %s", body)
	}
	if strings.Contains(string(body), "TenantID") || strings.Contains(string(body), "tenant_id") {
		t.Fatalf("the conflict data must be the transport turn: %s", body)
	}

	// Claim, then resolve; other 409s are plain conflicts without data.
	var claimed dto.MessagingTurn
	if err := json.Unmarshal(envelopeData(t, request(turn+"transfer", "sale", `{"expected_turn_version":1,"to_agent_id":"`+agentOf["sale"]+`"}`, 200)), &claimed); err != nil {
		t.Fatal(err)
	}
	if claimed.HandlingState != "STAFF_ACTIVE" || claimed.AssigneeAgentID == nil || *claimed.AssigneeAgentID != agentOf["sale"] || claimed.TeamID == nil || *claimed.TeamID != team {
		t.Fatalf("claim contract: %+v", claimed)
	}
	request(turn+"resolve", "owner", `{"expected_turn_version":2}`, 403)
	request(turn+"resolve", "sale", `{"expected_turn_version":2}`, 200)
	plain := request(turn+"resolve", "sale", `{"expected_turn_version":3}`, 409)
	if strings.Contains(string(plain), types.TurnVersionConflictCode) || strings.Contains(string(plain), `"data"`) {
		t.Fatalf("a business conflict is not a version conflict: %s", plain)
	}
	// A simulator conversation has no channel to send on.
	request(turn+"send", "sale", `{"expected_turn_version":3,"client_message_id":"`+uuid.NewString()+`","text":"Hi"}`, 409)
}

func envelopeData(t *testing.T, body []byte) json.RawMessage {
	t.Helper()
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil || len(envelope.Data) == 0 {
		t.Fatalf("missing success envelope: %s", body)
	}
	return envelope.Data
}

// The draft endpoints (P6): request validation, unknown drafts and the ask-bot version conflict body.
func TestDraftActionHTTPContract(t *testing.T) {
	previous := config.AppConfig
	if previous == nil {
		config.AppConfig = &config.Config{}
	}
	applog.GetLogger()
	t.Cleanup(func() { config.AppConfig = previous })
	ctx := context.Background()
	db := testutil.Database(t)
	tenant := uuid.NewString()
	tenants := repository.NewTenantDBRepository(db)
	if _, err := tenants.CreateTenant(ctx, &model.Tenant{ID: tenant, Name: "Inbox", Slug: tenant, OwnerID: "owner", Status: model.TenantStatusActive}, "owner"); err != nil {
		t.Fatal(err)
	}
	commands := service.NewMessagingCommandService(repository.NewMessagingRepository(db))
	ctrl := NewMessagingCommandController(validator.New(), commands)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(common.SetAuthInfo(c.Request.Context(), &types.AuthInfo{UserID: c.GetHeader("Test-Actor")}))
	})
	group := router.Group("/tenants/:tenantID")
	group.POST("/turns/:id/actions/ask-bot", ctrl.ActionAskBot)
	group.POST("/drafts/:draftID/approve", ctrl.ApproveDraft)
	group.POST("/drafts/:draftID/reject", ctrl.RejectDraft)
	request := func(path, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest("POST", "/tenants/"+tenant+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Test-Actor", "owner")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", path, body, res.Code, status, res.Body.String())
		}
		return res.Body.Bytes()
	}
	message, err := commands.Inbound(ctx, tenant, "owner", types.MessagingInbound{ExternalKey: "customer-1", DisplayName: "Customer", Body: "Hello", RequestKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	draft := "/drafts/" + uuid.NewString() + "/"
	request("/drafts/not-a-uuid/approve", `{"expected_turn_version":1,"client_message_id":"`+uuid.NewString()+`"}`, 400)
	request(draft+"approve", `{"client_message_id":"`+uuid.NewString()+`"}`, 400)
	request(draft+"approve", `{"expected_turn_version":1,"client_message_id":"x"}`, 400)
	request(draft+"approve", `{"expected_turn_version":1,"client_message_id":"`+uuid.NewString()+`","text":"`+strings.Repeat("a", 2001)+`"}`, 400)
	request(draft+"reject", `{}`, 400)
	request(draft+"approve", `{"expected_turn_version":1,"client_message_id":"`+uuid.NewString()+`"}`, 404)
	request(draft+"reject", `{"expected_turn_version":1}`, 404)
	// A conversation message is not a draft.
	request("/drafts/"+message.ID+"/reject", `{"expected_turn_version":1}`, 404)

	askBot := "/turns/" + message.TurnID + "/actions/ask-bot"
	request(askBot, `{}`, 400)
	var conflict dto.TurnVersionConflict
	if err := json.Unmarshal(request(askBot, `{"expected_turn_version":9}`, 409), &conflict); err != nil {
		t.Fatal(err)
	}
	if conflict.Code != types.TurnVersionConflictCode || conflict.Data.ID != message.TurnID || conflict.Data.Version != 1 {
		t.Fatalf("bad conflict body: %+v", conflict)
	}
	// Current version, but the turn waits for staff (the bot is off): a plain conflict.
	if plain := request(askBot, `{"expected_turn_version":1}`, 409); strings.Contains(string(plain), types.TurnVersionConflictCode) {
		t.Fatalf("a business conflict is not a version conflict: %s", plain)
	}
}

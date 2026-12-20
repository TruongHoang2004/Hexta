package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	applog "github.com/TruongHoang2004/Hexta/services/api/common/log"
	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/bottoken"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
)

// The bot action endpoints (P8a): a bot token scoped to the path's tenant is required; user tokens, other tenants'
// tokens and a missing secret are refused before any service call.
func TestBotActionHTTPContract(t *testing.T) {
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
	if _, err := tenants.CreateTenant(ctx, &model.Tenant{ID: tenant, Name: "Bot", Slug: tenant, OwnerID: "owner", Status: model.TenantStatusActive}, "owner"); err != nil {
		t.Fatal(err)
	}
	var bot, team string
	if err := db.Raw(`SELECT a.id FROM agents a JOIN bots b ON b.id = a.bot_id AND b.is_default WHERE a.tenant_id = ?`, tenant).Scan(&bot).Error; err != nil || bot == "" {
		t.Fatalf("bot agent %q %v", bot, err)
	}
	if err := db.Raw(`SELECT id FROM teams WHERE tenant_id = ? AND is_default`, tenant).Scan(&team).Error; err != nil {
		t.Fatal(err)
	}
	// The former reply mode suggest: the default bot agent enabled with review is the default agent (EPIC-013 R3).
	settings := service.NewAgentSettingsService(repository.NewMessagingRepository(db))
	if _, err := settings.UpdateAgent(ctx, tenant, "owner", bot, types.AgentInput{Name: types.DefaultBotName, TeamID: team, Enabled: true, ReviewRequired: true, Default: true}); err != nil {
		t.Fatal(err)
	}
	store := repository.NewMessagingRepository(db)
	commands := service.NewMessagingCommandService(store)
	requireThreadStateWrites(t, db, commands)
	message, err := commands.Inbound(ctx, tenant, "owner", types.MessagingInbound{ExternalKey: "c1", DisplayName: "Customer", Body: "alo", RequestKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	// The enabled bot agent's conversation starts with a bot session (EPIC-013 R4).
	session, err := store.CurrentTurn(ctx, tenant, message.ThreadID)
	if err != nil || session == nil || session.HandlerKind != types.HandlerBot {
		t.Fatalf("bot session %+v %v", session, err)
	}
	ctrl := NewMessagingCommandController(validator.New(), commands)
	signer := mustSigner(t, "bot-action-http-test-secret-32-bytes")
	route := func(auth *middleware.BotAuthMiddleware) *gin.Engine {
		router := gin.New()
		group := router.Group("/bot/tenants/:tenantID", auth.Require())
		group.POST("/turns/:id/actions/send", ctrl.BotSend)
		group.POST("/turns/:id/actions/transfer", ctrl.BotTransfer)
		return router
	}
	call := func(router *gin.Engine, tenantID, token, action, body string, status int) []byte {
		t.Helper()
		req := httptest.NewRequest("POST", "/bot/tenants/"+tenantID+"/turns/"+session.ID+"/actions/"+action, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", action, body, res.Code, status, res.Body.String())
		}
		return res.Body.Bytes()
	}
	transfer := `{"expected_turn_version":1,"reason":"ai_error"}`
	call(route(middleware.NewBotAuthMiddleware(&config.Config{})), tenant, "x", "transfer", transfer, 503)

	router := route(middleware.NewBotAuthMiddlewareWithSigner(signer))
	token, mintErr := signer.Mint(tenant, bot, time.Minute)
	if mintErr != nil {
		t.Fatal(mintErr)
	}
	otherTenant, _ := signer.Mint(uuid.NewString(), bot, time.Minute)
	forged, _ := mustSigner(t, "another-secret-for-forged-bot-tokens!").Mint(tenant, bot, time.Minute)
	call(router, tenant, "", "transfer", transfer, 401)
	call(router, tenant, forged, "transfer", transfer, 401)
	call(router, tenant, otherTenant, "transfer", transfer, 403)
	call(router, tenant, token, "transfer", `{"expected_turn_version":1,"reason":"staff_handoff"}`, 400)
	call(router, tenant, token, "transfer", `{"expected_turn_version":1,"reason":"bot_off"}`, 403)
	call(router, tenant, token, "send", `{"expected_turn_version":1,"request_id":"x","route":"handoff"}`, 400)
	call(router, tenant, token, "send", `{"expected_turn_version":1,"request_id":"`+uuid.NewString()+`","route":"answer","source":"ai","text":"hi","confidence":2}`, 400)
	call(router, tenant, token, "transfer", `{"expected_turn_version":9,"reason":"ai_error"}`, 409)

	var sent struct {
		Data dto.BotSendActionResponse `json:"data"`
	}
	body := call(router, tenant, token, "send", `{"expected_turn_version":1,"request_id":"`+uuid.NewString()+`","route":"clarify","source":"ai","text":"Bạn cần gì ạ?"}`, 200)
	if err := json.Unmarshal(body, &sent); err != nil || sent.Data.Status != types.ProposalPending || sent.Data.DraftMessageID == "" || sent.Data.Turn.ID != session.ID {
		t.Fatalf("bot send: %s", body)
	}
	var turn struct {
		Data dto.MessagingTurn `json:"data"`
	}
	body = call(router, tenant, token, "transfer", `{"expected_turn_version":`+itoa(sent.Data.Turn.Version)+`,"reason":"ai_error"}`, 200)
	if err := json.Unmarshal(body, &turn); err != nil || turn.Data.ID != session.ID || turn.Data.Lifecycle != "closed" || turn.Data.CloseCause != types.TurnCloseHandedOff ||
		turn.Data.HandoffReason != "ai_error" {
		t.Fatalf("bot transfer: %s", body)
	}
	// The bot's handover leaves the conversation waiting for its team (invariant 2); the closed session takes no
	// further bot action.
	thread, failure := store.Thread(ctx, tenant, message.ThreadID, false)
	if failure != nil || thread.State != types.ThreadWaiting || thread.WaitingReason != "ai_error" {
		t.Fatalf("thread after the bot's handover: %+v %v", thread, failure)
	}
	call(router, tenant, token, "send", `{"expected_turn_version":`+itoa(turn.Data.Version)+`,"request_id":"`+uuid.NewString()+`","route":"clarify","source":"ai","text":"Còn đó không?"}`, 409)
}

func mustSigner(t *testing.T, secret string) *bottoken.Signer {
	t.Helper()
	s, err := bottoken.New(secret)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func itoa(v int64) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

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
)

func TestMessagingHTTPFlowAndValidation(t *testing.T) {
	previous := config.AppConfig
	if previous == nil {
		config.AppConfig = &config.Config{}
	}
	applog.GetLogger()
	t.Cleanup(func() { config.AppConfig = previous })
	db := testutil.Database(t)
	tenant := uuid.NewString()
	for _, row := range []any{&model.Tenant{ID: tenant, Name: "Inbox", Slug: tenant, OwnerID: "owner", Status: model.TenantStatusActive}, &model.TenantMember{TenantID: tenant, UserID: "owner"}, &model.TenantMember{TenantID: tenant, UserID: "sale"}} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	store := repository.NewMessagingRepository(db)
	queries := NewMessagingQueryController(validator.New(), service.NewMessagingQueryService(store))
	ctrl := NewMessagingCommandController(validator.New(), service.NewMessagingCommandService(store))
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(common.SetAuthInfo(c.Request.Context(), &types.AuthInfo{UserID: c.GetHeader("Test-Actor")}))
	})
	group := router.Group("/tenants/:tenantID")
	group.GET("/conversations", queries.List)
	group.GET("/conversations/:id/messages", queries.Detail)
	group.POST("/simulator/messages", ctrl.Inbound)
	group.POST("/turns/:id/send-simulation", ctrl.Send)
	group.POST("/turns/:id/close", ctrl.CloseSession)
	group.POST("/turns/:id/outcome", ctrl.UpdateSessionOutcome)
	group.GET("/conversations/:id/sessions", queries.Sessions)
	request := func(method, path, actor, body string, status int) json.RawMessage {
		t.Helper()
		req := httptest.NewRequest(method, "/tenants/"+tenant+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Test-Actor", actor)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != status {
			t.Fatalf("%s: got %d, want %d: %s", path, res.Code, status, res.Body.String())
		}
		if strings.Contains(res.Body.String(), "request_hash") || strings.Contains(res.Body.String(), "request_key") && status == 200 {
			t.Fatal("internal request metadata exposed")
		}
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if status == 200 {
			if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil {
				t.Fatal(err)
			}
			if len(envelope.Data) == 0 {
				t.Fatal("missing success envelope")
			}
		}
		return envelope.Data
	}
	request("GET", "/conversations", "", "", 401)
	request("GET", "/conversations?limit=101", "sale", "", 400)
	request("GET", "/conversations?cursor=bad", "sale", "", 400)
	request("GET", "/conversations?filter=other", "sale", "", 400)
	request("GET", "/conversations/not-a-uuid/messages", "sale", "", 400)
	request("POST", "/simulator/messages", "sale", "{", 400)
	request("POST", "/simulator/messages", "sale", `{"body":"Hello"}`, 400)
	key := uuid.NewString()
	input := `{"external_key":"customer-1","display_name":"Customer","body":"Hello","request_key":"` + key + `"}`
	var message dto.MessagingMessage
	if err := json.Unmarshal(request("POST", "/simulator/messages", "sale", input, 200), &message); err != nil {
		t.Fatal(err)
	}
	request("POST", "/simulator/messages", "sale", input, 200)
	var detail dto.MessagingDetail
	if err := json.Unmarshal(request("GET", "/conversations/"+message.ThreadID+"/messages", "sale", "", 200), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Conversation.Source != "simulator" || len(detail.Messages) != 1 || detail.Conversation.Turn == nil {
		t.Fatal("bad detail contract")
	}
	// Turn commands go through the agent actions (their HTTP contract is TestTurnActionHTTPContract; the legacy
	// command routes were removed in P9); the service wrappers drive the same states here.
	commands := service.NewMessagingCommandService(store)
	ctx := context.Background()
	turn, cmdErr := commands.Command(ctx, tenant, "sale", detail.Conversation.Turn.ID, "claim", types.MessagingCommand{ExpectedVersion: 1})
	if cmdErr != nil {
		t.Fatal(cmdErr)
	}
	request("POST", "/turns/"+turn.ID+"/send-simulation", "owner", `{"expected_version":2,"context_revision":1,"body":"No","request_key":"`+uuid.NewString()+`"}`, 403)
	request("POST", "/turns/"+turn.ID+"/send-simulation", "sale", `{"expected_version":2,"context_revision":1,"body":"Reply","request_key":"`+uuid.NewString()+`"}`, 200)
	// The former reply mode suggest: the default bot agent enabled with review becomes the default agent (R3). The
	// tenant was written outside the synced paths, so its agent defaults are created first.
	if err := store.WithinAgentSettings(ctx, func(r repository.AgentSettingsStore) *apperrors.Error {
		_, err := r.LockDefaultAgent(ctx, tenant)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var bot, team string
	if err := db.Raw(`SELECT a.id FROM agents a JOIN bots b ON b.id = a.bot_id AND b.is_default WHERE a.tenant_id = ?`, tenant).Scan(&bot).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Raw(`SELECT id FROM teams WHERE tenant_id = ? AND is_default`, tenant).Scan(&team).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := service.NewAgentSettingsService(store).UpdateAgent(ctx, tenant, "owner", bot, types.AgentInput{Name: types.DefaultBotName, TeamID: team, Enabled: true, ReviewRequired: true, Default: true}); err != nil {
		t.Fatal(err)
	}
	returned, cmdErr := commands.Command(ctx, tenant, "sale", turn.ID, "return-to-bot", types.MessagingCommand{ExpectedVersion: 3})
	if cmdErr != nil || returned.HandlingState() != "BOT_ACTIVE" || returned.AssigneeID != nil {
		t.Fatal("bad bot control state", cmdErr)
	}
	reason := "customer_requested_staff"
	if _, cmdErr := commands.Command(ctx, tenant, "sale", turn.ID, "handoff", types.MessagingCommand{ExpectedVersion: 4, Reason: reason}); cmdErr != nil {
		t.Fatal(cmdErr)
	}
	request("POST", "/turns/"+turn.ID+"/send-simulation", "sale", `{"expected_version":5,"context_revision":2,"body":"No","request_key":"`+uuid.NewString()+`"}`, 403)

	// Conversation sessions: manual close, outcome edit and the session list.
	request("POST", "/turns/"+turn.ID+"/close", "owner", `{"expected_version":5}`, 400)
	request("POST", "/turns/"+turn.ID+"/close", "owner", `{"expected_version":5,"outcome":"sold"}`, 400)
	request("POST", "/turns/"+turn.ID+"/close", "owner", `{"expected_version":5,"outcome":"other","note":"`+strings.Repeat("n", 1001)+`"}`, 400)
	request("POST", "/turns/"+turn.ID+"/close", "sale", `{"expected_version":5,"outcome":"consulted"}`, 403)
	var closed dto.MessagingTurn
	if err := json.Unmarshal(request("POST", "/turns/"+turn.ID+"/close", "owner", `{"expected_version":5,"outcome":"consulted","note":"Sizes"}`, 200), &closed); err != nil {
		t.Fatal(err)
	}
	if closed.Lifecycle != "closed" || closed.HandlingState != "CLOSED" || closed.CloseCause != "closed_manually" || closed.Outcome != "consulted" || closed.Note != "Sizes" || closed.ClosedBy != "owner" {
		t.Fatal("bad session close contract", closed)
	}
	request("POST", "/turns/"+turn.ID+"/close", "owner", `{"expected_version":6,"outcome":"consulted"}`, 409)
	// The note bound applies after trimming, like the service: 1000 runes with surrounding spaces are accepted.
	note := strings.Repeat("ư", 1000)
	var edited dto.MessagingTurn
	if err := json.Unmarshal(request("POST", "/turns/"+turn.ID+"/outcome", "sale", `{"expected_version":6,"outcome":"order_placed","note":"  `+note+`  "}`, 200), &edited); err != nil {
		t.Fatal(err)
	}
	if edited.Note != note {
		t.Fatal("the stored note must be trimmed")
	}
	request("POST", "/turns/"+turn.ID+"/outcome", "sale", `{"expected_version":7,"outcome":"order_placed","note":"  `+note+`x  "}`, 400)
	request("GET", "/conversations/not-a-uuid/sessions", "sale", "", 400)
	request("GET", "/conversations/"+message.ThreadID+"/sessions?limit=0", "sale", "", 400)
	var sessions dto.MessagingSessionPage
	if err := json.Unmarshal(request("GET", "/conversations/"+message.ThreadID+"/sessions", "sale", "", 200), &sessions); err != nil {
		t.Fatal(err)
	}
	if len(sessions.Items) != 1 || sessions.Items[0].Turn.HandlingState != "CLOSED" || sessions.Items[0].Turn.Outcome != "order_placed" || sessions.Items[0].MessageCount != 2 || sessions.Items[0].FirstMessageID != message.ID || sessions.Items[0].Orders == nil {
		t.Fatal("bad session list contract", sessions)
	}
	request("POST", "/simulator/messages", "sale", `{"external_key":"a","display_name":"A","body":"`+strings.Repeat("a", 33000)+`","request_key":"`+uuid.NewString()+`"}`, 400)
}

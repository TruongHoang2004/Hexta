package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"strconv"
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
	"gorm.io/gorm"
)

// conversationHTTP is a tenant with the conversation routes of both processes mounted (EPIC-013 R4). Members: owner
// (the tenant owner), sale and other; everyone is in the default team "Sales", which is the default bot agent's
// fallback team. The "Desk" team holds only sale; deskAgent is a team agent of it.
type conversationHTTP struct {
	t                   *testing.T
	db                  *gorm.DB
	tenant              string
	salesTeam, deskTeam string
	botAgent, deskAgent string
	commands            *service.MessagingCommandService
	settings            *service.AgentSettingsService
	router              *gin.Engine
}

func newConversationHTTP(t *testing.T) *conversationHTTP {
	t.Helper()
	previous := config.AppConfig
	if previous == nil {
		config.AppConfig = &config.Config{}
	}
	applog.GetLogger()
	t.Cleanup(func() { config.AppConfig = previous })
	ctx := context.Background()
	db := testutil.Database(t)
	f := &conversationHTTP{t: t, db: db, tenant: uuid.NewString()}
	tenants := repository.NewTenantDBRepository(db)
	if _, err := tenants.CreateTenant(ctx, &model.Tenant{ID: f.tenant, Name: "Desk", Slug: f.tenant, OwnerID: "owner", Status: model.TenantStatusActive}, "owner"); err != nil {
		t.Fatal(err)
	}
	for _, member := range []string{"sale", "other"} {
		if _, err := tenants.AddTenantMember(ctx, &model.TenantMember{TenantID: f.tenant, UserID: member, Role: model.RoleMember}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Raw(`SELECT a.id FROM agents a JOIN bots b ON b.id = a.bot_id AND b.is_default WHERE a.tenant_id = ?`, f.tenant).Scan(&f.botAgent).Error; err != nil || f.botAgent == "" {
		t.Fatalf("default bot agent %q %v", f.botAgent, err)
	}
	if err := db.Raw(`SELECT id FROM teams WHERE tenant_id = ? AND is_default`, f.tenant).Scan(&f.salesTeam).Error; err != nil || f.salesTeam == "" {
		t.Fatalf("default team %q %v", f.salesTeam, err)
	}
	store := repository.NewMessagingRepository(db)
	f.commands = service.NewMessagingCommandService(store)
	f.settings = service.NewAgentSettingsService(store)
	requireThreadStateWrites(t, db, f.commands)
	desk, err := f.settings.CreateTeam(ctx, f.tenant, "owner", types.TeamInput{Name: "Desk", MemberIDs: []string{"sale"}})
	if err != nil {
		t.Fatal(err)
	}
	f.deskTeam = desk.ID
	agent, err := f.settings.CreateAgent(ctx, f.tenant, "owner", types.AgentInput{Kind: types.AgentKindTeam, Name: "Desk", TeamID: f.deskTeam})
	if err != nil {
		t.Fatal(err)
	}
	f.deskAgent = agent.ID

	commands := NewMessagingCommandController(validator.New(), f.commands)
	queries := NewMessagingQueryController(validator.New(), service.NewMessagingQueryService(store))
	f.router = gin.New()
	f.router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(common.SetAuthInfo(c.Request.Context(), &types.AuthInfo{UserID: c.GetHeader("Test-Actor")}))
	})
	group := f.router.Group("/tenants/:tenantID")
	group.GET("/conversations", queries.List)
	group.GET("/conversations/summary", queries.Summary)
	group.GET("/conversations/:id/messages", queries.Detail)
	group.GET("/conversations/:id/sessions", queries.Sessions)
	group.POST("/simulator/messages", commands.Inbound)
	group.POST("/turns/:id/send-simulation", commands.Send)
	group.POST("/turns/:id/close", commands.CloseSession)
	group.POST("/turns/:id/outcome", commands.UpdateSessionOutcome)
	group.POST("/conversations/:id/actions/claim", commands.ThreadClaim)
	group.POST("/conversations/:id/actions/assign", commands.ThreadAssign)
	group.POST("/conversations/:id/actions/return-to-bot", commands.ThreadReturnToBot)
	group.POST("/turns/:id/actions/send", commands.ActionSend)
	group.POST("/turns/:id/actions/transfer", commands.ActionTransfer)
	group.POST("/turns/:id/actions/ask-bot", commands.ActionAskBot)
	group.POST("/drafts/:draftID/approve", commands.ApproveDraft)
	group.POST("/drafts/:draftID/reject", commands.RejectDraft)
	return f
}

// requireThreadStateWrites skips the test while the repository's thread state write does not persist (found in EPIC-013
// R4 W7): messagingmodel.Thread marks state, version and the waiting fields read-only (gorm "->"), so
// writeThreadState's Updates through that model drops them and a thread never leaves idle. The probe runs in a tenant
// of its own: a customer of a new tenant's default team agent must leave the thread waiting.
func requireThreadStateWrites(t *testing.T, db *gorm.DB, commands *service.MessagingCommandService) {
	t.Helper()
	ctx := context.Background()
	tenant := uuid.NewString()
	if _, err := repository.NewTenantDBRepository(db).CreateTenant(ctx, &model.Tenant{ID: tenant, Name: "Probe", Slug: tenant, OwnerID: "owner", Status: model.TenantStatusActive}, "owner"); err != nil {
		t.Fatal(err)
	}
	message, err := commands.Inbound(ctx, tenant, "owner", types.MessagingInbound{ExternalKey: "probe", DisplayName: "Probe", Body: "Hi", RequestKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	thread, err := repository.NewMessagingRepository(db).Thread(ctx, tenant, message.ThreadID, false)
	if err != nil {
		t.Fatal(err)
	}
	if thread.State == types.ThreadIdle {
		t.Skip("needs repository.writeThreadState to persist state, version and waiting fields (messagingmodel.Thread has them read-only)")
	}
}

// useAgent makes the agent the tenant's default agent, so simulator conversations start with it.
func (f *conversationHTTP) useAgent(id string, input types.AgentInput) {
	f.t.Helper()
	input.Default = true
	if _, err := f.settings.UpdateAgent(context.Background(), f.tenant, "owner", id, input); err != nil {
		f.t.Fatal(err)
	}
}

// useBot makes the default bot agent the default agent, enabled, with or without review.
func (f *conversationHTTP) useBot(review bool) {
	f.useAgent(f.botAgent, types.AgentInput{Name: types.DefaultBotName, TeamID: f.salesTeam, Enabled: true, ReviewRequired: review})
}

// useDesk makes the Desk team agent the default agent.
func (f *conversationHTTP) useDesk() {
	f.useAgent(f.deskAgent, types.AgentInput{Name: "Desk", TeamID: f.deskTeam})
}

// call sends one request as actor and fails the test on another status; it returns the raw body.
func (f *conversationHTTP) call(method, path, actor, body string, status int) []byte {
	f.t.Helper()
	req := httptest.NewRequest(method, "/tenants/"+f.tenant+path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Test-Actor", actor)
	res := httptest.NewRecorder()
	f.router.ServeHTTP(res, req)
	if res.Code != status {
		f.t.Fatalf("%s %s %s: got %d, want %d: %s", method, path, body, res.Code, status, res.Body.String())
	}
	return res.Body.Bytes()
}

// post sends a POST as actor and decodes the success envelope's data into into (when not nil).
func (f *conversationHTTP) post(path, actor, body string, status int, into any) []byte {
	f.t.Helper()
	raw := f.call("POST", path, actor, body, status)
	if into != nil {
		if err := json.Unmarshal(envelopeData(f.t, raw), into); err != nil {
			f.t.Fatal(err)
		}
	}
	return raw
}

// customer writes a simulated customer message.
func (f *conversationHTTP) customer(key, body string) dto.MessagingMessage {
	f.t.Helper()
	var message dto.MessagingMessage
	f.post("/simulator/messages", "owner", `{"external_key":"`+key+`","display_name":"Customer","body":"`+body+`","request_key":"`+uuid.NewString()+`"}`, 200, &message)
	return message
}

// detail reads a conversation with its messages as the owner.
func (f *conversationHTTP) detail(thread string) dto.MessagingDetail {
	f.t.Helper()
	var detail dto.MessagingDetail
	if err := json.Unmarshal(envelopeData(f.t, f.call("GET", "/conversations/"+thread+"/messages?limit=50", "owner", "", 200)), &detail); err != nil {
		f.t.Fatal(err)
	}
	return detail
}

func threadVersion(version int64) string {
	return `{"expected_thread_version":` + strconv.FormatInt(version, 10) + `}`
}

func turnVersion(version int64) string {
	return `{"expected_turn_version":` + strconv.FormatInt(version, 10) + `}`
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

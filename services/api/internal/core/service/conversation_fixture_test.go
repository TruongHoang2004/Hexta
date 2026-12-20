package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/replymodel"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Shared fixtures of the conversation tests (EPIC-013 R4, target model of the thread, agent and session design). A
// fixture tenant has the agent defaults every tenant gets (E10: the default team holding every member, a disabled
// default AI bot with its bot agent and a default team agent) and an agent setup that replaces the former reply modes:
// which agent is the tenant's default agent (the agent of simulator threads and of connections without their own
// agent) and how its bot is configured.
const (
	// setupTeam: the default team agent is the default agent (E10). Every new conversation waits for the team
	// (new_conversation) and no bot answers.
	setupTeam = "team"
	// setupBotReview: the enabled default bot agent with review is the default agent (the former suggest mode). New
	// conversations open a bot session; every bot reply waits for staff review.
	setupBotReview = "bot_review"
	// setupBotAuto: the enabled default bot agent without review is the default agent (the former auto_send mode).
	// The bot sends its eligible replies itself.
	setupBotAuto = "bot_auto"
	// setupBotOff: the disabled default bot agent is the default agent. New conversations wait for its fallback team
	// with reason bot_off.
	setupBotOff = "bot_off"
)

// fakeAI stands in for the Python AIService; tests never call a live provider.
type fakeAI struct {
	mu        sync.Mutex
	err       error
	startErrs []error // consumed by successive StartRun calls before err applies; such a call never reaches the AI
	accepted  bool    // a StartRun committed the run; until then GetRun reports the run as not found
	pending   int     // GetRun/StartRun report running this many more times
	run       types.AIRun
	started   []types.AIRunRequest
	polled    int
	cancelled []string
}

func (f *fakeAI) result(req types.AIRunRequest) types.AIRun {
	if f.pending > 0 {
		f.pending--
		return types.AIRun{RunID: req.RunID, Status: types.AIRunRunning}
	}
	run := f.run
	run.RunID = req.RunID
	if run.Status == "" {
		run.Status = types.AIRunSucceeded
	}
	run.ContextRevision = req.ContextRevision
	return run
}

func (f *fakeAI) StartRun(_ context.Context, req types.AIRunRequest) (types.AIRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, req)
	if len(f.startErrs) > 0 {
		err := f.startErrs[0]
		f.startErrs = f.startErrs[1:]
		return types.AIRun{}, err
	}
	if f.err != nil {
		return types.AIRun{}, f.err
	}
	f.accepted = true
	return f.result(req), nil
}

func (f *fakeAI) GetRun(_ context.Context, _, runID string) (types.AIRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.polled++
	if f.err != nil {
		return types.AIRun{}, f.err
	}
	if !f.accepted {
		return types.AIRun{}, types.ErrAIRunNotFound
	}
	return f.result(f.started[len(f.started)-1]), nil
}

func (f *fakeAI) CancelRun(_ context.Context, _, runID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelled = append(f.cancelled, runID)
	return nil
}

type botFixture struct {
	salesFixture
	messaging    *messagingFacade
	router       *ReplyRouterService
	settings     *AgentSettingsService
	scripts      *ScriptService
	instructions *AIInstructionsService
	ai           *fakeAI
	// runtime is the bot worker (P9b: the only bot runtime); route() feeds it the agent events.
	runtime *BotRuntimeService
	actions *inProcessActions
	seen    map[string]bool
}

// withRuntime wires the bot worker to the fixture's services, acting in-process as the bot action endpoint would.
func (b botFixture) withRuntime() botFixture {
	repo := repository.NewMessagingRepository(b.db)
	b.actions = &inProcessActions{b: b}
	b.runtime = NewBotRuntimeService(repo, b.router, b.actions)
	if b.seen == nil {
		b.seen = map[string]bool{}
	}
	b.actions.b = b
	return b
}

// routeWith runs one bot worker pass with another decision logic (router) and/or another bot action service
// (commands, whose store may be decorated); nil keeps the fixture's.
func (b botFixture) routeWith(t *testing.T, router *ReplyRouterService, commands *MessagingCommandService) int {
	t.Helper()
	if router == nil {
		router = b.router
	}
	actions := &inProcessActions{b: b, commands: commands}
	b.runtime = NewBotRuntimeService(repository.NewMessagingRepository(b.db), router, actions)
	return b.route(t)
}

// botFixtureFrom builds the bot services on an existing fixture: the agent defaults exist and every member is in the
// default team, but the agent setup is left as it is (E10: the default team agent).
func botFixtureFrom(t *testing.T, f salesFixture) botFixture {
	t.Helper()
	joinDefaultTeam(t, f)
	repo := repository.NewMessagingRepository(f.db)
	b := botFixture{salesFixture: f, messaging: NewMessagingService(repo), settings: NewAgentSettingsService(repo),
		scripts:      NewScriptService(repository.NewScriptRepository(f.db), repository.NewTenantDBRepository(f.db)),
		instructions: NewAIInstructionsService(repository.NewAIInstructionsRepository(f.db)), ai: &fakeAI{}}
	b.router = NewReplyRouterService(repo, b.scripts, b.instructions, b.ai)
	return b.withRuntime()
}

// newBotFixture builds a tenant with the given agent setup (one of the setup constants; "" keeps the E10 defaults,
// the same as setupTeam) and the bot worker.
func newBotFixture(t *testing.T, setup string) botFixture {
	t.Helper()
	b := botFixtureFrom(t, salesTestFixture(t))
	if setup != "" {
		b.setAgent(t, setup)
	}
	return b
}

// joinDefaultTeam makes sure both fixture tenants have their agent defaults (E10) and puts every current member in
// the tenant's default team, as joining a tenant does in production (the sales fixture inserts its members directly).
func joinDefaultTeam(t *testing.T, f salesFixture) {
	t.Helper()
	ctx := context.Background()
	repo := repository.NewMessagingRepository(f.db)
	for _, tenant := range []string{f.tenant, f.other} {
		if err := repo.WithinAgentSettings(ctx, func(r repository.AgentSettingsStore) *apperrors.Error {
			_, err := r.LockDefaultAgent(ctx, tenant)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.Exec(`INSERT INTO team_members (tenant_id, team_id, member_id, created_at)
		SELECT m.tenant_id, tm.id, m.user_id, now() FROM tenant_members m JOIN teams tm ON tm.tenant_id = m.tenant_id AND tm.is_default
		WHERE m.tenant_id IN (?, ?) ON CONFLICT DO NOTHING`, f.tenant, f.other).Error; err != nil {
		t.Fatal(err)
	}
}

// tenantAgents returns the fixture tenant's default bot agent and its default team's team agent, as stored now.
func (b botFixture) tenantAgents(t *testing.T) (bot, team types.Agent) {
	t.Helper()
	ctx := context.Background()
	repo := repository.NewMessagingRepository(b.db)
	botAgent := scanID(t, b, `SELECT a.id FROM agents a JOIN bots bt ON bt.tenant_id = a.tenant_id AND bt.id = a.bot_id
		WHERE a.tenant_id = ? AND bt.is_default`, b.tenant)
	teamAgent := scanID(t, b, `SELECT a.id FROM agents a JOIN teams tm ON tm.tenant_id = a.tenant_id AND tm.id = a.team_id AND tm.is_default
		WHERE a.tenant_id = ? AND a.kind = 'team' ORDER BY a.is_default DESC, a.created_at, a.id LIMIT 1`, b.tenant)
	for _, id := range []string{botAgent, teamAgent} {
		value, err := repo.Agent(ctx, b.tenant, id)
		if err != nil || value == nil {
			t.Fatalf("agent %s: %v", id, err)
		}
		if value.Kind == types.AgentKindBot {
			bot = *value
		} else {
			team = *value
		}
	}
	return bot, team
}

// defaultTeam returns the ID of the fixture tenant's default team (every member is in it).
func (b botFixture) defaultTeam(t *testing.T) string {
	t.Helper()
	return scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
}

// setAgent applies an agent setup (see the setup constants) through the owner's agent settings.
func (b botFixture) setAgent(t *testing.T, setup string) {
	t.Helper()
	ctx := context.Background()
	bot, team := b.tenantAgents(t)
	update := func(value types.Agent, enabled, review, isDefault bool) {
		t.Helper()
		if _, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, value.ID, types.AgentInput{Name: value.Name, TeamID: value.TeamID,
			Enabled: enabled, ReviewRequired: review, InactivityMinutes: value.InactivityMinutes, Default: isDefault}); err != nil {
			t.Fatalf("agent setup %s: %v", setup, err)
		}
	}
	switch setup {
	case setupBotReview:
		update(bot, true, true, true)
	case setupBotAuto:
		update(bot, true, false, true)
	case setupBotOff:
		update(bot, false, true, true)
	case setupTeam:
		update(team, true, true, true)
		update(bot, false, true, false)
	default:
		t.Fatalf("unknown agent setup %q", setup)
	}
}

// setBot enables or disables the default bot agent (and its review) without moving the default flag.
func (b botFixture) setBot(t *testing.T, enabled, review bool) {
	t.Helper()
	bot, _ := b.tenantAgents(t)
	if _, err := b.settings.UpdateAgent(context.Background(), b.tenant, b.owner, bot.ID, types.AgentInput{Name: bot.Name, TeamID: bot.TeamID,
		Enabled: enabled, ReviewRequired: review, InactivityMinutes: bot.InactivityMinutes, Default: bot.Default}); err != nil {
		t.Fatal(err)
	}
}

func (b botFixture) activeScript(t *testing.T, trigger, answer string) types.ScriptVersion {
	t.Helper()
	ctx := context.Background()
	script, err := b.scripts.Create(ctx, b.tenant, b.owner, uuid.NewString(), types.ScriptCreateInput{Name: trigger, Content: types.ScriptContent{Triggers: []string{trigger}, Answer: answer}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.scripts.Activate(ctx, b.tenant, b.owner, script.ID, script.Versions[0].ID, script.Version); err != nil {
		t.Fatal(err)
	}
	return script.Versions[0]
}

// customer stores a simulated customer message on the simulator thread of key (the default agent's thread).
func (b botFixture) customer(t *testing.T, key, body string) *types.MessagingMessage {
	t.Helper()
	message, err := b.messaging.Inbound(context.Background(), b.tenant, b.sale, types.MessagingInbound{ExternalKey: key, DisplayName: "Customer", Body: body, RequestKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	return message
}

// route runs the bot worker as production does (P9b): every new agent event of the tenant is handled in order, then
// waiting AI runs that are due advance. It returns how many decisions were completed.
func (b botFixture) route(t *testing.T) int {
	t.Helper()
	ctx := context.Background()
	before := b.doneDecisions(t)
	var rows []struct{ ID, Payload string }
	if err := b.db.Raw(`SELECT id, payload FROM conversation_outbox WHERE tenant_id = ? AND event_type = ? ORDER BY created_at, id`,
		b.tenant, model.DomainEventAgentEvent).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if b.seen[row.ID] {
			continue
		}
		b.seen[row.ID] = true
		var e agent.AgentEvent
		if err := json.Unmarshal([]byte(row.Payload), &e); err != nil {
			t.Fatal(err)
		}
		if err := b.runtime.HandleEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	for range 50 {
		n, err := b.runtime.RunDue(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}
	return b.doneDecisions(t) - before
}

func (b botFixture) doneDecisions(t *testing.T) int {
	t.Helper()
	var count int64
	if err := b.db.Raw(`SELECT count(*) FROM bot_runtime_decisions WHERE tenant_id = ? AND status = 'done' AND COALESCE(outcome, '') <> 'stale'`, b.tenant).Scan(&count).Error; err != nil {
		t.Fatal(err)
	}
	return int(count)
}

// inProcessActions calls the bot action service directly, as the HTTP endpoint would, mapping its answers like the
// botaction client.
type inProcessActions struct {
	b        botFixture
	commands *MessagingCommandService
	sends    []types.BotSendInput
	handoffs []string
	fail     error
}

func (a *inProcessActions) Send(ctx context.Context, tenant, agentID, turn string, input types.BotSendInput) (string, error) {
	a.sends = append(a.sends, input)
	if a.fail != nil {
		return "", a.fail
	}
	commands := a.commands
	if commands == nil {
		commands = a.b.messaging.MessagingCommandService
	}
	result, err := commands.BotSend(ctx, tenant, agentID, turn, input)
	switch {
	case err == nil:
		return result.Status, nil
	case string(err.Code) == types.TurnVersionConflictCode:
		return "", ErrBotActionStale
	case err.GetHttpStatus() >= 400 && err.GetHttpStatus() < 500:
		return "", ErrBotActionRefused
	default:
		return "", err
	}
}

func (a *inProcessActions) Handoff(ctx context.Context, tenant, agentID, turn string, version int64, reason string) error {
	a.handoffs = append(a.handoffs, reason)
	if _, err := a.b.messaging.BotHandoff(ctx, tenant, agentID, turn, version, reason); err != nil {
		return err
	}
	return nil
}

func (b botFixture) detail(t *testing.T, thread string) types.MessagingDetail {
	t.Helper()
	detail, err := b.messaging.Detail(context.Background(), b.tenant, b.sale, thread, types.MessagingQuery{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	return detail
}

// thread reads a thread as it is now (state, version, waiting fields).
func (b botFixture) thread(t *testing.T, thread string) types.MessagingThread {
	t.Helper()
	return b.detail(t, thread).Conversation.Thread
}

// turnOf returns the thread's latest session (the open one, else the most recently closed); the thread must have one.
func (b botFixture) turnOf(t *testing.T, thread string) types.MessagingTurn {
	t.Helper()
	turn := b.detail(t, thread).Conversation.Turn
	if turn == nil {
		t.Fatalf("thread %s has no session", thread)
	}
	return *turn
}

// requireThread checks a thread's state and waiting reason ("" for a thread that does not wait) and returns it.
func (b botFixture) requireThread(t *testing.T, step, thread, state, reason string) types.MessagingThread {
	t.Helper()
	value := b.thread(t, thread)
	requireThreadState(t, step, value, state, reason)
	return value
}

// requireThreadState checks a thread's state and waiting fields: both are set exactly while it waits.
func requireThreadState(t *testing.T, step string, thread types.MessagingThread, state, reason string) {
	t.Helper()
	if thread.State != state || thread.WaitingReason != reason || (thread.WaitingSince != nil) != (state == types.ThreadWaiting) {
		t.Fatalf("%s: thread state %q reason %q since %v, want %q %q", step, thread.State, thread.WaitingReason, thread.WaitingSince, state, reason)
	}
}

// claim takes the thread as actor at its current version (thread action claim): from waiting, or from the bot.
func (b botFixture) claim(t *testing.T, actor, thread string) types.MessagingConversation {
	t.Helper()
	conversation, err := b.messaging.ClaimThread(context.Background(), b.tenant, actor, thread, b.thread(t, thread).Version)
	if err != nil {
		t.Fatalf("claim by %s: %v", actor, err)
	}
	if conversation.Turn == nil || !conversation.Turn.HandledBy(actor) || conversation.Thread.State != types.ThreadMember {
		t.Fatalf("claim by %s did not open their session: %+v", actor, conversation)
	}
	return *conversation
}

// assign gives the thread to member as the tenant owner at its current version (thread action assign).
func (b botFixture) assign(t *testing.T, thread, member string) types.MessagingConversation {
	t.Helper()
	conversation, err := b.messaging.AssignThread(context.Background(), b.tenant, b.owner, thread, types.ThreadAssignInput{ExpectedVersion: b.thread(t, thread).Version, MemberID: member})
	if err != nil {
		t.Fatalf("assign to %s: %v", member, err)
	}
	return *conversation
}

// returnToBot hands the thread back to its bot as actor at its current version (thread action return-to-bot).
func (b botFixture) returnToBot(t *testing.T, actor, thread string) types.MessagingConversation {
	t.Helper()
	conversation, err := b.messaging.ReturnThreadToBot(context.Background(), b.tenant, actor, thread, b.thread(t, thread).Version)
	if err != nil {
		t.Fatalf("return to bot by %s: %v", actor, err)
	}
	return *conversation
}

// release ends actor's member session to the team (session action transfer to team) with the reason ("" is
// staff_handoff).
func (b botFixture) release(t *testing.T, actor, thread, reason string) types.MessagingConversation {
	t.Helper()
	turn := b.turnOf(t, thread)
	conversation, err := b.messaging.TransferTurn(context.Background(), b.tenant, actor, turn.ID, types.TurnTransferInput{ExpectedVersion: turn.Version, To: types.TransferToTeam, Reason: reason})
	if err != nil {
		t.Fatalf("release by %s: %v", actor, err)
	}
	return *conversation
}

// reply sends a simulated reply as the member who handles the thread's open session.
func (b botFixture) reply(t *testing.T, actor, thread, body string) *types.MessagingMessage {
	t.Helper()
	turn := b.turnOf(t, thread)
	message, err := b.messaging.SendSimulation(context.Background(), b.tenant, actor, turn.ID, types.MessagingCommand{ExpectedVersion: turn.Version,
		ContextRevision: turn.ContextRevision, Body: body, RequestKey: uuid.NewString()})
	if err != nil {
		t.Fatalf("reply by %s: %v", actor, err)
	}
	return message
}

func (b botFixture) proposals(t *testing.T, turn string) []replymodel.Proposal {
	t.Helper()
	rows := []replymodel.Proposal{}
	if err := b.db.Where("tenant_id = ? AND turn_id = ?", b.tenant, turn).Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

func outbound(detail types.MessagingDetail) []types.MessagingMessage {
	result := []types.MessagingMessage{}
	for _, m := range detail.Messages {
		if m.Direction == "outbound" {
			result = append(result, m)
		}
	}
	return result
}

// waiting rebuilds the read model (standing in for the projector) and returns the Desk waiting count and the threads
// listed under the waiting filter.
func (b botFixture) waiting(t *testing.T) (int64, map[string]types.MessagingConversation) {
	t.Helper()
	ctx := context.Background()
	page, err := b.messaging.Conversations(ctx, b.tenant, b.sale, types.MessagingQuery{Limit: 50, Filter: types.FilterWaiting})
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]types.MessagingConversation{}
	for _, item := range page.Items {
		listed[item.Thread.ID] = item
	}
	summary, err := b.messaging.Summary(ctx, b.tenant, b.sale)
	if err != nil {
		t.Fatal(err)
	}
	return summary.WaitingStaff, listed
}

// messagingFixture is a tenant on its agent defaults (E10: the default team agent is the default agent, every member
// in the default team) with one simulated customer message: the thread waits for the team (new_conversation) and has
// no session yet.
func messagingFixture(t *testing.T) (salesFixture, *messagingFacade, *types.MessagingMessage, types.MessagingThread) {
	t.Helper()
	f := salesTestFixture(t)
	joinDefaultTeam(t, f)
	s := NewMessagingService(repository.NewMessagingRepository(f.db))
	message, err := s.Inbound(context.Background(), f.tenant, f.sale, types.MessagingInbound{ExternalKey: "customer-1", DisplayName: "Customer", Body: "Hello", RequestKey: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	return f, s, message, threadOf(t, f, s, message.ThreadID)
}

// threadOf reads a thread as it is now.
func threadOf(t *testing.T, f salesFixture, s *messagingFacade, thread string) types.MessagingThread {
	t.Helper()
	detail, err := s.Detail(context.Background(), f.tenant, f.owner, thread, types.MessagingQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	return detail.Conversation.Thread
}

// latestTurn reads the thread's latest session; nil when it never had one.
func latestTurn(t *testing.T, f salesFixture, s *messagingFacade, thread string) *types.MessagingTurn {
	t.Helper()
	detail, err := s.Detail(context.Background(), f.tenant, f.owner, thread, types.MessagingQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	return detail.Conversation.Turn
}

// mustClaim takes a thread as actor at its current version and returns the member session it opened.
func mustClaim(t *testing.T, f salesFixture, s *messagingFacade, actor, thread string) types.MessagingTurn {
	t.Helper()
	conversation, err := s.ClaimThread(context.Background(), f.tenant, actor, thread, threadOf(t, f, s, thread).Version)
	if err != nil {
		t.Fatalf("claim by %s: %v", actor, err)
	}
	if conversation.Turn == nil || !conversation.Turn.HandledBy(actor) {
		t.Fatalf("claim by %s opened no session of theirs: %+v", actor, conversation)
	}
	return *conversation.Turn
}

// enableBot makes the enabled default bot agent (with review) the default agent, so threads created from now on are
// bot threads; threads that already exist keep their agent (D11).
func enableBot(t *testing.T, f salesFixture) {
	t.Helper()
	botFixtureFrom(t, f).setAgent(t, setupBotReview)
}

// requireVersionConflict checks a session version conflict whose data is the session as it is now.
func requireVersionConflict(t *testing.T, step string, err *apperrors.Error, current types.MessagingTurn) {
	t.Helper()
	if err == nil || err.GetHttpStatus() != 409 || string(err.Code) != types.TurnVersionConflictCode {
		t.Fatalf("%s: want 409 %s, got %v", step, types.TurnVersionConflictCode, err)
	}
	data, ok := err.Data.(types.MessagingTurn)
	if !ok || data.ID != current.ID || data.Version != current.Version || data.Lifecycle != current.Lifecycle ||
		data.HandlerKind != current.HandlerKind || data.HandlerMemberID != current.HandlerMemberID {
		t.Fatalf("%s: conflict data %+v, want the current session %+v", step, err.Data, current)
	}
}

// requireThreadConflict checks a thread version conflict whose data is the conversation as it is now.
func requireThreadConflict(t *testing.T, step string, err *apperrors.Error, current types.MessagingThread) {
	t.Helper()
	if err == nil || err.GetHttpStatus() != 409 || string(err.Code) != types.ThreadVersionConflictCode {
		t.Fatalf("%s: want 409 %s, got %v", step, types.ThreadVersionConflictCode, err)
	}
	data, ok := err.Data.(types.MessagingConversation)
	if !ok || data.Thread.ID != current.ID || data.Thread.Version != current.Version || data.Thread.State != current.State {
		t.Fatalf("%s: conflict data %+v, want the current thread %+v", step, err.Data, current)
	}
}

// requirePlainStatus checks an error that is not a version conflict.
func requirePlainStatus(t *testing.T, step string, err *apperrors.Error, status int) {
	t.Helper()
	if err == nil || err.GetHttpStatus() != status || string(err.Code) == types.TurnVersionConflictCode ||
		string(err.Code) == types.ThreadVersionConflictCode || err.Data != nil {
		t.Fatalf("%s: want plain %d, got %v", step, status, err)
	}
}

// receiveChannelText consumes one live inbound text from a connected page, as the connector would publish it.
func receiveChannelText(t *testing.T, f salesFixture, conn types.ChannelConnection, psid, id, text string) {
	t.Helper()
	e := messaging.MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: f.tenant, OccurredAt: time.Now()}, Platform: "facebook", ConnectionID: conn.ID, ConnectionVersion: conn.Version, AccountID: conn.AccountID, ConversationKey: psid, MessageID: id, SourceIdentity: "message:" + id, Sender: psid, Recipient: conn.AccountID, Direction: "inbound", Text: text, SourceAt: time.Now(), Acquisition: "webhook", Purpose: "live"}
	if err := NewIngressService(repository.NewIngressRepository(f.db)).Consume(context.Background(), e); err != nil {
		t.Fatal(err)
	}
}

// receiveChannelEvent consumes one live inbound event from a connected page (media-only when text is empty) and
// returns the thread it landed on: the customer's engaged thread, else their newest one.
func receiveChannelEvent(t *testing.T, f salesFixture, conn types.ChannelConnection, psid, text string) types.MessagingThread {
	t.Helper()
	id := uuid.NewString()
	e := messaging.MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: f.tenant, OccurredAt: time.Now()}, Platform: "facebook", ConnectionID: conn.ID, ConnectionVersion: conn.Version, AccountID: conn.AccountID, ConversationKey: psid, MessageID: id, SourceIdentity: "message:" + id, Sender: psid, Recipient: conn.AccountID, Direction: "inbound", Text: text, SourceAt: time.Now(), Acquisition: "webhook", Purpose: "live"}
	if text == "" {
		e.UnsupportedMedia = []string{"sticker"}
	}
	if err := NewIngressService(repository.NewIngressRepository(f.db)).Consume(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	return customerThread(t, f.db, f.tenant, psid)
}

// customerThread returns the channel customer's engaged thread, else their most recently updated one.
func customerThread(t *testing.T, db *gorm.DB, tenant, psid string) types.MessagingThread {
	t.Helper()
	var row messagingmodel.Thread
	if err := db.Where("tenant_id = ? AND recipient_id = ?", tenant, psid).Order("(state <> 'idle') DESC, updated_at DESC, id DESC").First(&row).Error; err != nil {
		t.Fatal(err)
	}
	return types.MessagingThread{ID: row.ID, TenantID: row.TenantID, AgentID: row.AgentID, State: row.State, Version: row.Version, LastSeq: row.LastSeq}
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func auditCount(t *testing.T, db *gorm.DB, tenant, entity, action string) int64 {
	t.Helper()
	var count int64
	if err := db.Model(&model.AuditLog{}).Where("tenant_id = ? AND entity_id = ? AND action = ?", tenant, entity, action).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

func scanID(t *testing.T, b botFixture, query string, args ...any) string {
	t.Helper()
	var id string
	if err := b.db.Raw(query, args...).Scan(&id).Error; err != nil {
		t.Fatal(err)
	}
	return id
}

func threadRouting(t *testing.T, b botFixture, thread string) types.AgentRouting {
	t.Helper()
	routing, err := repository.NewMessagingRepository(b.db).ThreadRouting(context.Background(), b.tenant, thread)
	if err != nil {
		t.Fatal(err)
	}
	return routing
}

// backdate moves a session's recorded activity into the past without touching its version, like real elapsed time.
func backdate(t *testing.T, db *gorm.DB, tenant, turn string, age time.Duration) time.Time {
	t.Helper()
	at := time.Now().UTC().Add(-age).Truncate(time.Microsecond)
	if err := db.Table("messaging_turns").Where("tenant_id = ? AND id = ?", tenant, turn).Update("last_activity_at", at).Error; err != nil {
		t.Fatal(err)
	}
	return at
}

func loadTurn(t *testing.T, db *gorm.DB, tenant, id string) types.MessagingTurn {
	t.Helper()
	turn, err := repository.NewMessagingRepository(db).Turn(context.Background(), tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	return *turn
}

func expireOnce(t *testing.T, db *gorm.DB) int {
	t.Helper()
	_, closed, err := NewTurnExpiryService(repository.NewMessagingRepository(db)).ExpireDue(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return closed
}

func botDecisions(t *testing.T, b botFixture, turn string) []types.BotDecision {
	t.Helper()
	var rows []struct {
		ID, Mode, Status, Route, Outcome, RequestedBy string
		Attempts                                      int
	}
	if err := b.db.Raw(`SELECT id, mode, status, COALESCE(route, '') AS route, COALESCE(outcome, '') AS outcome, COALESCE(requested_by, '') AS requested_by,
		attempts FROM bot_runtime_decisions WHERE turn_id = ? ORDER BY created_at`, turn).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	result := make([]types.BotDecision, len(rows))
	for i, row := range rows {
		result[i] = types.BotDecision{ID: row.ID, Mode: row.Mode, Status: row.Status, Route: row.Route, Outcome: row.Outcome, RequestedBy: row.RequestedBy, Attempts: row.Attempts}
	}
	return result
}

// routingJobs counts the bot's open work on a session (P9b): customer message events on the bot session the bot worker
// has not handled yet, plus its waiting decisions (AI runs, ask-bot requests).
func routingJobs(t *testing.T, b botFixture, turn string) int {
	t.Helper()
	count := 0
	var rows []struct{ ID, Payload string }
	if err := b.db.Raw(`SELECT id, payload FROM conversation_outbox WHERE tenant_id = ? AND aggregate_id = ? AND event_type = ?`,
		b.tenant, turn, model.DomainEventAgentEvent).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		var e agent.AgentEvent
		if b.seen[row.ID] || json.Unmarshal([]byte(row.Payload), &e) != nil {
			continue
		}
		if e.EventType != agent.EventMessageCreated || e.Direction != agent.DirectionInbound || e.AssigneeAgentID == nil {
			continue
		}
		routing := threadRouting(t, b, e.ThreadID)
		if routing.BotOn() && routing.BotAgentID == *e.AssigneeAgentID {
			count++
		}
	}
	var waiting int64
	if err := b.db.Raw(`SELECT count(*) FROM bot_runtime_decisions WHERE tenant_id = ? AND turn_id = ? AND status = 'waiting'`, b.tenant, turn).Scan(&waiting).Error; err != nil {
		t.Fatal(err)
	}
	return count + int(waiting)
}

func conversationEvents(t *testing.T, db *gorm.DB, tenant string) []model.DomainEvent {
	t.Helper()
	var rows []model.DomainEvent
	if err := db.Table("conversation_outbox").Where("tenant_id = ? AND event_type = ?", tenant, model.DomainEventConversationChanged).Order("created_at, id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

// envelope wraps an outbox row exactly like the relay does before publishing.
func envelope(t *testing.T, e model.DomainEvent) []byte {
	t.Helper()
	value, err := json.Marshal(events.Envelope{SchemaVersion: 1, EventID: e.ID, EventType: e.EventType, TenantID: e.TenantID, AggregateID: e.AggregateID, OccurredAt: time.Now().UTC(), Data: json.RawMessage(e.Payload)})
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// projectAllEvents applies the tenant's conversation events through the projector, oldest first or newest first.
func projectAllEvents(t *testing.T, b botFixture, newestFirst bool) {
	t.Helper()
	ctx := context.Background()
	projector := NewConversationProjector(b.messaging.views)
	all := conversationEvents(t, b.db, b.tenant)
	for i := range all {
		e := all[i]
		if newestFirst {
			e = all[len(all)-1-i]
		}
		tenant, change, ok := projector.Decode(envelope(t, e))
		if !ok || change == nil {
			t.Fatal("undecodable event")
		}
		if err := projector.Project(ctx, tenant, *change); err != nil {
			t.Fatal(err)
		}
	}
}

func conversationView(t *testing.T, b botFixture, thread string) messagingmodel.ConversationView {
	t.Helper()
	var view messagingmodel.ConversationView
	if err := b.db.Where("tenant_id = ? AND thread_id = ?", b.tenant, thread).First(&view).Error; err != nil {
		t.Fatal(err)
	}
	return view
}

// agentEventLog reads the tenant's agent events from the outbox in commit order and names their IDs, so each
// service step can assert exactly the events it committed.
type agentEventLog struct {
	b     botFixture
	names map[string]string
	seen  map[string]bool
}

// newAgentEventLog names the default bot agent "bot"; tests name sessions (and other bot agents) in names.
func newAgentEventLog(t *testing.T, b botFixture) *agentEventLog {
	t.Helper()
	bot, _ := b.tenantAgents(t)
	return &agentEventLog{b: b, names: map[string]string{bot.ID: "bot"}, seen: map[string]bool{}}
}

func (l *agentEventLog) name(id *string) string {
	if id == nil {
		return "-"
	}
	if name, ok := l.names[*id]; ok {
		return name
	}
	return "?" + *id
}

// expect checks that the events committed since the previous call are exactly want, in order. Each is
// "<event type> <bot agent or -> [<direction>] @<session name>": the bot agent is set exactly on a bot session's events.
func (l *agentEventLog) expect(t *testing.T, step string, want ...string) {
	t.Helper()
	var rows []model.DomainEvent
	if err := l.b.db.Table("conversation_outbox").Where("tenant_id = ? AND event_type = ?", l.b.tenant, model.DomainEventAgentEvent).Order("created_at, id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, row := range rows {
		if l.seen[row.ID] {
			continue
		}
		l.seen[row.ID] = true
		var e agent.AgentEvent
		if err := json.Unmarshal([]byte(row.Payload), &e); err != nil || e.Validate() != nil || e.EventID != row.ID || row.AggregateID != e.TurnID || e.TenantID != l.b.tenant {
			t.Fatalf("%s: invalid agent event row %+v", step, row)
		}
		// The event carries the session's committed state: its version after the change.
		var version int64
		if err := l.b.db.Raw(`SELECT version FROM messaging_turns WHERE tenant_id = ? AND id = ?`, l.b.tenant, e.TurnID).Scan(&version).Error; err != nil || e.TurnVersion < 1 || e.TurnVersion > version {
			t.Fatalf("%s: event version %d outside the session's history (now %d)", step, e.TurnVersion, version)
		}
		label := fmt.Sprintf("%s %s", e.EventType, l.name(e.AssigneeAgentID))
		if e.Direction != "" {
			label += " " + e.Direction
		}
		got = append(got, label+" @"+l.name(&e.TurnID))
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%s: agent events\n got %q\nwant %q", step, got, want)
	}
}


// botSend calls the bot agent's send action as agent on the session, at the session's version unless the input names
// one, with a fresh request ID unless the input names one.
func botSend(b botFixture, agent string, turn types.MessagingTurn, input types.BotSendInput) (*types.BotSendResult, *apperrors.Error) {
	if input.ExpectedVersion == 0 {
		input.ExpectedVersion = turn.Version
	}
	if input.RequestID == "" {
		input.RequestID = uuid.NewString()
	}
	return b.messaging.BotSend(context.Background(), b.tenant, agent, turn.ID, input)
}

// botAgentID returns the fixture tenant's default bot agent.
func (b botFixture) botAgentID(t *testing.T) string {
	t.Helper()
	bot, _ := b.tenantAgents(t)
	return bot.ID
}

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var statsHour = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

type statsFixture struct {
	db                *gorm.DB
	tenant, other     string
	connection        string
	botAgent, bot     string
	otherAgent        string
	proposalWithUsage string
}

func (f *statsFixture) at(minutes int) time.Time {
	return statsHour.Add(time.Duration(minutes) * time.Minute)
}

// newThread stores an idle thread of the agent (bound to connection when not empty).
func (f *statsFixture) newThread(t *testing.T, tenant, agent, connection string, created time.Time) string {
	t.Helper()
	thread := uuid.NewString()
	var conn, recipient any
	if connection != "" {
		conn, recipient = connection, "psid-"+thread
	}
	require.NoError(t, f.db.Exec(`INSERT INTO messaging_threads (id, tenant_id, external_key, display_name, created_at, updated_at, connection_id, recipient_id, agent_id)
		VALUES (?, ?, ?, 'Customer', ?, ?, ?, ?, ?)`, thread, tenant, "key-"+thread, created, created, conn, recipient, agent).Error)
	return thread
}

// openSession opens a session of the thread for the handler (bot, or the member named) starting after the thread's last
// number, and moves the thread to that state, as OpenSession does.
func (f *statsFixture) openSession(t *testing.T, thread, member string, opened time.Time) string {
	t.Helper()
	turn, kind := uuid.Must(uuid.NewV7()).String(), types.HandlerBot
	var handler any
	if member != "" {
		kind, handler = types.HandlerMember, member
	}
	require.NoError(t, f.db.Exec(`INSERT INTO messaging_turns (id, tenant_id, thread_id, lifecycle, handler_kind, handler_member_id, context_revision, version, last_activity_at, first_seq, opened_at)
		SELECT ?, tenant_id, id, 'open', ?, ?, 1, 1, ?, last_seq + 1, ? FROM messaging_threads WHERE id = ?`, turn, kind, handler, opened, opened, thread).Error)
	require.NoError(t, f.db.Exec(`UPDATE messaging_threads SET state = ?, waiting_since = NULL, waiting_reason = NULL, version = version + 1 WHERE id = ?`, kind, thread).Error)
	return turn
}

// closeSession closes the session with the cause at the thread's last number, as CloseTurn does: a handover leaves the
// thread waiting with its reason, every other cause idle.
func (f *statsFixture) closeSession(t *testing.T, turn, cause string, closed time.Time) {
	t.Helper()
	var by, outcome, reason any
	switch cause {
	case types.TurnCloseManual:
		by, outcome = "sale", "other"
	case types.TurnCloseTakenOver:
		by = "sale"
	case types.TurnCloseHandedOff:
		reason = "business_review"
	}
	require.NoError(t, f.db.Exec(`UPDATE messaging_turns u SET lifecycle = 'closed', closed_at = ?, close_cause = ?, closed_by = ?, outcome = ?, handoff_reason = ?,
		version = u.version + 1, last_seq = (SELECT th.last_seq FROM messaging_threads th WHERE th.tenant_id = u.tenant_id AND th.id = u.thread_id) WHERE id = ?`,
		closed, cause, by, outcome, reason, turn).Error)
	state, since := types.ThreadIdle, any(nil)
	if reason != nil {
		state, since = types.ThreadWaiting, closed
	}
	require.NoError(t, f.db.Exec(`UPDATE messaging_threads th SET state = ?, waiting_since = ?, waiting_reason = ?, version = th.version + 1
		FROM messaging_turns u WHERE u.id = ? AND th.tenant_id = u.tenant_id AND th.id = u.thread_id`, state, since, reason, turn).Error)
}

// message stores a message of the thread; a conversation message takes the thread's next number (EPIC-013 R1), a draft
// takes none.
func (f *statsFixture) message(t *testing.T, thread, direction, status, delivery string, author any, created time.Time) string {
	t.Helper()
	id := uuid.NewString()
	draft := "none"
	if status == "draft" {
		draft = "pending"
	}
	require.NoError(t, f.db.Exec(`WITH seq AS (UPDATE messaging_threads th SET last_seq = th.last_seq + 1 WHERE th.id = ? AND ? = 'none' RETURNING th.last_seq)
		INSERT INTO messaging_messages (id, tenant_id, thread_id, direction, actor_id, body, request_key, request_hash, status, created_at, delivery_status, author_agent_id, draft_state, thread_seq)
		SELECT ?, tenant_id, id, ?, 'actor', 'text', ?, 'h', ?, ?, ?, ?, ?, (SELECT last_seq FROM seq) FROM messaging_threads WHERE id = ?`,
		thread, draft, id, direction, uuid.NewString(), status, created, delivery, author, draft, thread).Error)
	return id
}

func (f *statsFixture) proposal(t *testing.T, turn, trigger, status, source, reason string, bot any, sent any, tokens [3]int64, created time.Time) string {
	t.Helper()
	id := uuid.NewString()
	var text, src any
	if source != "" {
		text, src = "reply", source
	}
	require.NoError(t, f.db.Exec(`INSERT INTO messaging_reply_proposals (id, tenant_id, thread_id, turn_id, trigger_message_id, context_revision, status, route, source, text,
		reason, sent_message_id, bot_agent_id, ai_input_tokens, ai_output_tokens, ai_cached_input_tokens, version, created_at, updated_at)
		SELECT ?, tenant_id, thread_id, id, ?, 1, ?, 'answer', ?, ?, ?, ?, ?, ?, ?, ?, 2, ?, ? FROM messaging_turns WHERE id = ?`,
		id, trigger, status, src, text, nullIfEmpty(reason), sent, bot, tokens[0], tokens[1], tokens[2], created, created, turn).Error)
	return id
}

func nullIfEmpty(value string) any {
	if value == "" {
		return nil
	}
	return value
}

// newStatsFixture stores two tenants. Tenant A has a connection (bound to a channel) and a bot agent. In the hour
// 10:00-11:00 UTC (minutes after 10:00):
//
//   - conversation 1 (connection): a bot session opened at 5; customer message at 10, bot reply at 12 (first reply: 2
//     minutes), a failed reply at 20 and a draft at 15 (no message); five proposals; the bot hands over at 25 (a
//     handoff, not a closed conversation); a customer message at 26 while the thread waits (no session); a member
//     session opened at 28 whose first reply (29) precedes its first customer message (30), so it has no first reply
//     time; closed by the member at 40 (a closed conversation); a customer message at 70, in the next hour, while idle.
//   - conversation 2 (connection): a bot session opened at 45; customer message at 46, bot reply at 50 (first reply: 4
//     minutes); expired at 55 (a closed conversation).
//   - conversation 3 (simulator): a bot session opened at 30; customer message at 31; a member takes over at 33 (neither
//     a handoff nor a closed conversation) and replies at 34 in a session without a customer message.
//
// Tenant B has one simulator conversation with one customer message at 33.
func newStatsFixture(t *testing.T) *statsFixture {
	t.Helper()
	db := testutil.Database(t)
	f := &statsFixture{db: db, bot: uuid.NewString(), botAgent: uuid.NewString(), otherAgent: uuid.NewString()}
	f.tenant = seedTenant(t, db, model.TenantStatusActive, "owner-a")
	f.other = seedTenant(t, db, model.TenantStatusActive, "owner-b")
	f.connection = seedConnection(t, db, f.tenant, types.ChannelStatusActive)
	require.NoError(t, db.Exec(`INSERT INTO agents (id, tenant_id, bot_id, status, review_policy, created_at, updated_at, kind, name, team_id)
		VALUES (?, ?, ?, 'active', 'none', now(), now(), 'bot', 'Bot', ?)`,
		f.botAgent, f.tenant, f.bot, statsTeam(t, db, f.tenant)).Error)
	require.NoError(t, db.Exec(`INSERT INTO agents (id, tenant_id, status, review_policy, created_at, updated_at, kind, name, team_id)
		VALUES (?, ?, 'active', 'none', now(), now(), 'team', 'Sales', ?)`,
		f.otherAgent, f.other, statsTeam(t, db, f.other)).Error)

	first := f.newThread(t, f.tenant, f.botAgent, f.connection, f.at(5))
	bot := f.openSession(t, first, "", f.at(5))
	inbound := f.message(t, first, "inbound", "received", "received", nil, f.at(10))
	reply := f.message(t, first, "outbound", "channel", "sent", f.botAgent, f.at(12))
	f.message(t, first, "outbound", "channel", "failed", nil, f.at(20))
	f.message(t, first, "outbound", "draft", "received", nil, f.at(15))
	f.proposalWithUsage = f.proposal(t, bot, inbound, "auto_sent", "ai", "ai_decision", f.botAgent, reply, [3]int64{100, 20, 40}, f.at(11))
	f.proposal(t, bot, inbound, "handed_off", "", "business_review", nil, nil, [3]int64{}, f.at(24))
	f.proposal(t, bot, inbound, "discarded", "ai", "ai_decision", nil, nil, [3]int64{10, 5, 0}, f.at(21))
	f.proposal(t, bot, inbound, "pending", "ai", "internal_id_in_text", nil, nil, [3]int64{}, f.at(22))
	f.proposal(t, bot, inbound, "no_candidate", "", "ai_timeout", nil, nil, [3]int64{}, f.at(23))
	f.closeSession(t, bot, types.TurnCloseHandedOff, f.at(25))
	f.message(t, first, "inbound", "received", "received", nil, f.at(26))
	member := f.openSession(t, first, "sale", f.at(28))
	f.message(t, first, "outbound", "channel", "sent", nil, f.at(29))
	f.message(t, first, "inbound", "received", "received", nil, f.at(30))
	f.closeSession(t, member, types.TurnCloseManual, f.at(40))
	f.message(t, first, "inbound", "received", "received", nil, f.at(70)) // the next hour

	second := f.newThread(t, f.tenant, f.botAgent, f.connection, f.at(45))
	expiring := f.openSession(t, second, "", f.at(45))
	f.message(t, second, "inbound", "received", "received", nil, f.at(46))
	f.message(t, second, "outbound", "channel", "sent", f.botAgent, f.at(50))
	f.closeSession(t, expiring, types.TurnCloseExpired, f.at(55))

	simulator := f.newThread(t, f.tenant, f.botAgent, "", f.at(30))
	takenOver := f.openSession(t, simulator, "", f.at(30))
	f.message(t, simulator, "inbound", "simulated", "received", nil, f.at(31))
	f.closeSession(t, takenOver, types.TurnCloseTakenOver, f.at(33))
	f.openSession(t, simulator, "sale", f.at(33))
	f.message(t, simulator, "outbound", "simulated", "received", nil, f.at(34))

	foreign := f.newThread(t, f.other, f.otherAgent, "", f.at(32))
	f.message(t, foreign, "inbound", "simulated", "received", nil, f.at(33))
	return f
}

func (f *statsFixture) rollup(t *testing.T, repo *StatsRepository) {
	t.Helper()
	ran, err := repo.Rollup(context.Background(), statsHour.Add(-time.Hour), statsHour.Add(3*time.Hour), statsHour.Add(2*time.Hour))
	require.Nil(t, err)
	require.True(t, ran)
}

// The session measures follow the sessions (EPIC-013 R4): closed conversations are sessions that expired or were closed
// by a person, handoffs are bot sessions handed over to the team, and the first reply time is per session, from the
// first customer message of its range to its first reply. The fixture's conversations stay consistent throughout.
func TestStatsRollupCountsEveryMeasure(t *testing.T) {
	f := newStatsFixture(t)
	repo := NewStatsRepository(f.db)
	f.rollup(t, repo)
	ctx := context.Background()

	totals, err := repo.Totals(ctx, f.tenant, types.StatsScope{}, statsHour, statsHour.Add(2*time.Hour))
	require.Nil(t, err)
	require.Equal(t, types.StatsTotals{
		// Customer messages: conversation 1 at 10:10, 10:26, 10:30 and 11:10, conversation 2 at 10:46, the simulator's at
		// 10:31; the draft is no message.
		InboundMessages: 6, OutboundMessages: 5, FailedMessages: 1,
		NewConversations: 3, ClosedConversations: 2, ActiveCustomers: 3,
		Handoffs: 1, AISent: 1, AIAutoSent: 1, AIDiscarded: 1, AIErrors: 1, AIHeld: 1,
		// The bot answered 10:10 at 10:12 (2 minutes) and 10:46 at 10:50 (4 minutes); neither member session has a wait.
		FirstResponseMsSum: 360000, FirstResponseCount: 2,
		AIInputTokens: 110, AIOutputTokens: 25, AICachedInputTokens: 40,
	}, totals)
	requireConsistentConversations(t, f.db)
}

func TestStatsScopeNarrowsToChannelAndBot(t *testing.T) {
	f := newStatsFixture(t)
	repo := NewStatsRepository(f.db)
	f.rollup(t, repo)
	ctx := context.Background()
	from, to := statsHour, statsHour.Add(2*time.Hour)

	channel, err := repo.ResolveScope(ctx, f.tenant, types.StatsFilter{ConnectionID: f.connection})
	require.Nil(t, err)
	require.Equal(t, []string{f.connection}, channel.ConnectionIDs)
	byChannel, err := repo.Totals(ctx, f.tenant, channel, from, to)
	require.Nil(t, err)
	// The simulator conversation has no connection, so the channel figures leave it out.
	require.Equal(t, int64(5), byChannel.InboundMessages)
	require.Equal(t, int64(2), byChannel.NewConversations)
	require.Equal(t, int64(2), byChannel.ClosedConversations)
	require.Equal(t, int64(2), byChannel.ActiveCustomers)

	bot, err := repo.ResolveScope(ctx, f.tenant, types.StatsFilter{BotID: f.bot})
	require.Nil(t, err)
	require.True(t, bot.BotScoped)
	require.Equal(t, f.botAgent, bot.BotAgentID)
	byBot, err := repo.Totals(ctx, f.tenant, bot, from, to)
	require.Nil(t, err)
	// What the bot made: its replies, its handover, its decision, its tokens and the waits it answered; no customer
	// message and no closed conversation is its own.
	require.Equal(t, types.StatsTotals{OutboundMessages: 2, Handoffs: 1, AISent: 1, AIAutoSent: 1, FirstResponseMsSum: 360000, FirstResponseCount: 2,
		AIInputTokens: 100, AIOutputTokens: 20, AICachedInputTokens: 40}, byBot)

	// Another tenant's channel or bot resolves to nothing: zero figures, no error that tells tenants apart.
	foreign, err := repo.ResolveScope(ctx, f.other, types.StatsFilter{ConnectionID: f.connection})
	require.Nil(t, err)
	require.True(t, foreign.NoMatch)
	none, err := repo.Totals(ctx, f.other, foreign, from, to)
	require.Nil(t, err)
	require.Equal(t, types.StatsTotals{}, none)
}

func TestStatsTenantIsolation(t *testing.T) {
	f := newStatsFixture(t)
	repo := NewStatsRepository(f.db)
	f.rollup(t, repo)
	ctx := context.Background()

	other, err := repo.Totals(ctx, f.other, types.StatsScope{}, statsHour, statsHour.Add(2*time.Hour))
	require.Nil(t, err)
	require.Equal(t, types.StatsTotals{InboundMessages: 1, NewConversations: 1, ActiveCustomers: 1}, other, "tenant B sees only its own conversation")
	mine, err := repo.Totals(ctx, f.tenant, types.StatsScope{}, statsHour, statsHour.Add(2*time.Hour))
	require.Nil(t, err)
	require.Equal(t, int64(6), mine.InboundMessages, "tenant B's message is not in tenant A's figures")
	series, err := repo.Series(ctx, f.other, types.StatsScope{}, statsHour, statsHour.Add(2*time.Hour), types.StatsGranularityHour, "UTC")
	require.Nil(t, err)
	require.Len(t, series, 1, "the store returns only buckets with data; the service fills the gaps")
	for _, point := range series {
		require.Equal(t, int64(0), point.AISent+point.Handoffs+point.OutboundMessages, "none of tenant A's replies or decisions reach tenant B")
	}
}

func TestStatsRollupIsIdempotentAndReplacesTheWindow(t *testing.T) {
	f := newStatsFixture(t)
	repo := NewStatsRepository(f.db)
	ctx := context.Background()
	through, err := repo.RolledThrough(ctx)
	require.Nil(t, err)
	require.Nil(t, through)

	f.rollup(t, repo)
	first, err := repo.Totals(ctx, f.tenant, types.StatsScope{}, statsHour, statsHour.Add(2*time.Hour))
	require.Nil(t, err)
	// A row inside the window that no source supports is derived data gone stale; the next run removes it.
	require.NoError(t, f.db.Exec(`INSERT INTO stats_hourly (tenant_id, bucket_hour, inbound_messages) VALUES (?, ?, 99)`, f.tenant, statsHour.Add(90*time.Minute).Truncate(time.Hour).Add(time.Hour)).Error)
	// A row outside the window stays.
	require.NoError(t, f.db.Exec(`INSERT INTO stats_hourly (tenant_id, bucket_hour, inbound_messages) VALUES (?, ?, 7)`, f.tenant, statsHour.Add(-48*time.Hour)).Error)
	f.rollup(t, repo)
	second, err := repo.Totals(ctx, f.tenant, types.StatsScope{}, statsHour, statsHour.Add(3*time.Hour))
	require.Nil(t, err)
	require.Equal(t, first, second)
	old, err := repo.Totals(ctx, f.tenant, types.StatsScope{}, statsHour.Add(-49*time.Hour), statsHour.Add(-47*time.Hour))
	require.Nil(t, err)
	require.Equal(t, int64(7), old.InboundMessages)

	through, err = repo.RolledThrough(ctx)
	require.Nil(t, err)
	require.True(t, through.Equal(statsHour.Add(2*time.Hour)))
	earliest, err := repo.EarliestActivity(ctx)
	require.Nil(t, err)
	require.True(t, earliest.Equal(f.at(5)))
}

func TestStatsSeriesBucketsByHourAndLocalDay(t *testing.T) {
	f := newStatsFixture(t)
	repo := NewStatsRepository(f.db)
	f.rollup(t, repo)
	ctx := context.Background()

	hours, err := repo.Series(ctx, f.tenant, types.StatsScope{}, statsHour, statsHour.Add(2*time.Hour), types.StatsGranularityHour, "UTC")
	require.Nil(t, err)
	require.Len(t, hours, 2)
	require.True(t, hours[0].Bucket.Equal(statsHour))
	require.Equal(t, int64(5), hours[0].InboundMessages)
	require.Equal(t, int64(3), hours[0].ActiveCustomers)
	require.True(t, hours[1].Bucket.Equal(statsHour.Add(time.Hour)))
	require.Equal(t, int64(1), hours[1].InboundMessages)
	require.Equal(t, int64(1), hours[1].ActiveCustomers)

	// 10:00Z is 17:00 on 2026-12-01 in Ho Chi Minh City: one local day, starting 2026-11-30T17:00Z.
	days, err := repo.Series(ctx, f.tenant, types.StatsScope{}, statsHour, statsHour.Add(2*time.Hour), types.StatsGranularityDay, "Asia/Ho_Chi_Minh")
	require.Nil(t, err)
	require.Len(t, days, 1)
	require.True(t, days[0].Bucket.Equal(time.Date(2026, 11, 30, 17, 0, 0, 0, time.UTC)), days[0].Bucket.String())
	require.Equal(t, int64(6), days[0].InboundMessages)
	require.Equal(t, int64(3), days[0].ActiveCustomers, "a customer who wrote in two hours of the day counts once")

	open, err := repo.OpenConversations(ctx, f.tenant, types.StatsScope{})
	require.Nil(t, err)
	require.Equal(t, int64(0), open, "the read model is empty in this fixture; open counts come from messaging_conversation_views")
}

func TestStatsRollupYieldsToAnotherInstance(t *testing.T) {
	f := newStatsFixture(t)
	repo := NewStatsRepository(f.db)
	tx := f.db.Begin()
	t.Cleanup(func() { tx.Rollback() })
	require.NoError(t, tx.Exec(`SELECT pg_advisory_xact_lock(?)`, statsRollupLockKey).Error)

	ran, err := repo.Rollup(context.Background(), statsHour, statsHour.Add(time.Hour), statsHour)
	require.Nil(t, err)
	require.False(t, ran, "a second instance must skip, not wait or write")
	var rows int64
	require.NoError(t, f.db.Raw(`SELECT count(*) FROM stats_hourly`).Scan(&rows).Error)
	require.Zero(t, rows)
}

func TestProposalUsageRoundTripsThroughTheRepository(t *testing.T) {
	f := newStatsFixture(t)
	repo := NewMessagingRepository(f.db)
	ctx := context.Background()
	got, err := repo.Proposal(ctx, f.tenant, f.proposalWithUsage, false)
	require.Nil(t, err)
	require.Equal(t, types.TokenUsage{InputTokens: 100, OutputTokens: 20, CachedInputTokens: 40}, got.Usage)

	got.Version++
	got.Usage = types.TokenUsage{InputTokens: 300, OutputTokens: 50, CachedInputTokens: 120}
	require.Nil(t, repo.SaveProposal(ctx, *got))
	again, err := repo.Proposal(ctx, f.tenant, f.proposalWithUsage, false)
	require.Nil(t, err)
	require.Equal(t, got.Usage, again.Usage)

	// The table refuses a cached count above the input count.
	require.Error(t, f.db.Exec(`UPDATE messaging_reply_proposals SET ai_cached_input_tokens = ai_input_tokens + 1 WHERE id = ?`, f.proposalWithUsage).Error)
}

// statsTeam stores a default team for a fixture tenant written outside the synced paths (every agent has a team since
// EPIC-013 R3).
func statsTeam(t *testing.T, db *gorm.DB, tenant string) string {
	t.Helper()
	id := uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO teams (id, tenant_id, name, is_default, created_at, updated_at) VALUES (?, ?, 'Sales', true, now(), now())`, id, tenant).Error)
	return id
}

// Without any conversation (a new installation, or right after the EPIC-013 R4 reset) the rollup has no earliest
// activity and nothing rolled through; neither is an error.
func TestStatsRollupStateOnAnEmptyDatabase(t *testing.T) {
	repo := NewStatsRepository(testutil.Database(t))
	ctx := context.Background()
	earliest, err := repo.EarliestActivity(ctx)
	require.Nil(t, err)
	require.Nil(t, earliest)
	through, err := repo.RolledThrough(ctx)
	require.Nil(t, err)
	require.Nil(t, through)
}

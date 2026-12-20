//go:build w7a

package service

import (
	"context"
	"testing"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/google/uuid"
)

// Thread and session actions (EPIC-013 R4, design sections 4.2, 4.5 and 4.6). Thread actions (claim, assign, return to
// the bot) are fenced by expected_thread_version and answer a stale one with THREAD_VERSION_CONFLICT carrying the
// conversation; session actions (transfer, send) are fenced by expected_turn_version and answer TURN_VERSION_CONFLICT
// carrying the session. A session has one handler from open to close: a conversation changes hands by closing one
// session and opening the next.

// faTeamAgentTo creates a team of the given members and points the tenant's default team agent at it (D14: the
// agent's threads follow its new team at once). It returns the team.
func faTeamAgentTo(t *testing.T, b botFixture, name string, members ...string) types.Team {
	t.Helper()
	ctx := context.Background()
	team, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: name, MemberIDs: members})
	if err != nil {
		t.Fatal(err)
	}
	_, agent := b.tenantAgents(t)
	if _, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, agent.ID, types.AgentInput{Name: agent.Name, TeamID: team.ID,
		InactivityMinutes: agent.InactivityMinutes, Default: agent.Default}); err != nil {
		t.Fatal(err)
	}
	return team
}

// faSessions reads every session of a thread, oldest first.
func faSessions(t *testing.T, b botFixture, thread string) []messagingmodel.Turn {
	t.Helper()
	var rows []messagingmodel.Turn
	if err := b.db.Where("tenant_id = ? AND thread_id = ?", b.tenant, thread).Order("id").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	return rows
}

// faAuditCount counts the audit rows of an action on an entity.
func faAuditCount(t *testing.T, b botFixture, entity, action string) int64 {
	t.Helper()
	return auditCount(t, b.db, b.tenant, entity, action)
}

func TestThreadClaimAuthorityAndConflicts(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupTeam)
	log := newAgentEventLog(t, b)
	thread := b.customer(t, "c1", "alo").ThreadID
	waiting := b.requireThread(t, "setup", thread, types.ThreadWaiting, types.WaitingNewConversation)
	log.expect(t, "a message while the thread waits belongs to no session")
	claim := func(actor string, version int64) (*types.MessagingConversation, *apperrors.Error) {
		return b.messaging.ClaimThread(ctx, b.tenant, actor, thread, version)
	}

	// Bounds come first; another tenant does not find the thread; outsiders are refused.
	_, err := claim(b.sale, 0)
	requirePlainStatus(t, "no version", err, 400)
	_, err = b.messaging.ClaimThread(ctx, b.tenant, b.sale, "not-a-uuid", waiting.Version)
	requirePlainStatus(t, "bad thread id", err, 400)
	_, err = b.messaging.ClaimThread(ctx, b.other, b.owner, thread, waiting.Version)
	requirePlainStatus(t, "another tenant", err, 404)
	_, err = claim("stranger", waiting.Version)
	requirePlainStatus(t, "non-member", err, 403)
	_, err = claim("", waiting.Version)
	requirePlainStatus(t, "no actor", err, 401)

	// E8 and D14: only a member of the agent's team (or the owner) may take it, evaluated at action time against the
	// agent's current team.
	faTeamAgentTo(t, b, "Support", b.peer)
	_, err = claim(b.sale, waiting.Version)
	requirePlainStatus(t, "member outside the agent's team", err, 403)

	// A stale version is a thread version conflict carrying the conversation as it is now; nothing changes.
	_, err = claim(b.peer, waiting.Version-1)
	requireThreadConflict(t, "stale claim", err, waiting)
	b.requireThread(t, "after refusals", thread, types.ThreadWaiting, types.WaitingNewConversation)

	claimed, err := claim(b.peer, waiting.Version)
	if err != nil || claimed.Thread.State != types.ThreadMember || claimed.Thread.Version != waiting.Version+1 || claimed.Turn == nil ||
		!claimed.Turn.HandledBy(b.peer) || claimed.Turn.Version != 1 || claimed.Turn.HandlerKind != types.HandlerMember {
		t.Fatalf("claim of a waiting thread: %+v %v", claimed, err)
	}
	requireThreadState(t, "claimed", claimed.Thread, types.ThreadMember, "")
	log.names[claimed.Turn.ID] = "s1"
	log.expect(t, "claim opens the member's session", "conversation.assigned - @s1")
	if faAuditCount(t, b, thread, "messaging.claim") != 1 {
		t.Fatal("claim must be audited on the thread")
	}

	// Someone handles it now: the handler and another member are refused at the current version, the old version
	// conflicts.
	_, err = claim(b.peer, claimed.Thread.Version)
	requirePlainStatus(t, "claim own session again", err, 409)
	_, err = claim(b.owner, claimed.Thread.Version)
	requirePlainStatus(t, "claim another member's session", err, 409)
	_, err = claim(b.peer, waiting.Version)
	requireThreadConflict(t, "claim at the waiting version", err, claimed.Thread)
	log.expect(t, "refused claims emit nothing")

	// An idle thread has nothing to take: the customer's next message starts it again (D12).
	if _, err := b.messaging.CloseSession(ctx, b.tenant, b.peer, claimed.Turn.ID, types.SessionInput{ExpectedVersion: claimed.Turn.Version, Outcome: "consulted"}); err != nil {
		t.Fatal(err)
	}
	idle := b.requireThread(t, "closed", thread, types.ThreadIdle, "")
	_, err = claim(b.peer, idle.Version)
	requirePlainStatus(t, "claim an idle thread", err, 409)
	if len(faSessions(t, b, thread)) != 1 {
		t.Fatal("refused claims must not open sessions")
	}
}

// Taking a conversation over from the bot closes the bot's session (taken_over) and opens the member's; the bot's
// session is never reopened and the next session is a different one (design invariant 4).
func TestThreadClaimTakesOverFromTheBot(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	log := newAgentEventLog(t, b)
	thread := b.customer(t, "c1", "alo").ThreadID
	bot := b.turnOf(t, thread)
	before := b.requireThread(t, "bot session", thread, types.ThreadBot, "")
	log.names[bot.ID] = "bot1"
	log.expect(t, "a bot session opens with the message", "conversation.assigned bot @bot1", "message.created bot inbound @bot1")

	_, err := b.messaging.ClaimThread(ctx, b.tenant, "stranger", thread, before.Version)
	requirePlainStatus(t, "non-member", err, 403)
	conversation := b.claim(t, b.sale, thread)
	if conversation.Thread.Version != before.Version+2 || conversation.Turn.ID == bot.ID {
		t.Fatalf("takeover: %+v", conversation)
	}
	closed := loadTurn(t, b.db, b.tenant, bot.ID)
	if closed.Lifecycle != types.TurnClosed || closed.CloseCause != types.TurnCloseTakenOver || closed.ClosedBy != b.sale || closed.HandlerKind != types.HandlerBot ||
		closed.LastSeq == nil || *closed.LastSeq != 1 || conversation.Turn.FirstSeq != 2 {
		t.Fatalf("the bot session must close as taken over at its range end: %+v / %+v", closed, conversation.Turn)
	}
	log.names[conversation.Turn.ID] = "m1"
	log.expect(t, "takeover", "conversation.resolved bot @bot1", "conversation.assigned - @m1")
	// The bot's session at its old version is gone for the bot: its send is a version conflict, at the closed version a
	// plain conflict.
	_, err = botSend(b, b.botAgentID(t), bot, types.BotSendInput{Route: types.RouteClarify, Source: types.SourceAI, Text: "Dạ?"})
	requireVersionConflict(t, "bot send on the taken session", err, closed)
	_, err = botSend(b, b.botAgentID(t), closed, types.BotSendInput{Route: types.RouteClarify, Source: types.SourceAI, Text: "Dạ?"})
	requirePlainStatus(t, "bot send on the closed session", err, 409)
}

func TestThreadAssignAuthorityAndConflicts(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	thread := b.customer(t, "c1", "alo").ThreadID
	bot := b.turnOf(t, thread)
	current := b.thread(t, thread)
	assign := func(actor, member string, version int64) (*types.MessagingConversation, *apperrors.Error) {
		return b.messaging.AssignThread(ctx, b.tenant, actor, thread, types.ThreadAssignInput{ExpectedVersion: version, MemberID: member})
	}

	// Owner only, checked before the thread is read; bounds and the target member are checked too.
	_, err := assign(b.sale, b.peer, current.Version)
	requirePlainStatus(t, "member assigns", err, 403)
	_, err = assign(b.sale, b.peer, current.Version-1)
	requirePlainStatus(t, "member assigns at a stale version", err, 403)
	_, err = assign(b.owner, "", current.Version)
	requirePlainStatus(t, "no member", err, 400)
	_, err = assign(b.owner, b.peer, 0)
	requirePlainStatus(t, "no version", err, 400)
	_, err = assign(b.owner, "stranger", current.Version)
	requirePlainStatus(t, "not a tenant member", err, 400)
	_, err = b.messaging.AssignThread(ctx, b.other, b.owner, thread, types.ThreadAssignInput{ExpectedVersion: current.Version, MemberID: b.owner})
	requirePlainStatus(t, "another tenant", err, 404)
	// The target must be in the agent's team now (D14): the bot agent's fallback team becomes Support (peer only).
	support, err := b.settings.CreateTeam(ctx, b.tenant, b.owner, types.TeamInput{Name: "Support", MemberIDs: []string{b.peer}})
	if err != nil {
		t.Fatal(err)
	}
	botAgent, _ := b.tenantAgents(t)
	if _, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, botAgent.ID, types.AgentInput{Name: botAgent.Name, TeamID: support.ID, Enabled: true,
		ReviewRequired: true, InactivityMinutes: botAgent.InactivityMinutes, Default: botAgent.Default}); err != nil {
		t.Fatal(err)
	}
	_, err = assign(b.owner, b.sale, current.Version)
	requirePlainStatus(t, "member outside the agent's team", err, 400)
	_, err = assign(b.owner, b.peer, current.Version-1)
	requireThreadConflict(t, "stale assign", err, current)

	// From the bot: the bot's session closes (taken_over, by the owner) and the member's opens.
	assigned, err := assign(b.owner, b.peer, current.Version)
	if err != nil || !assigned.Turn.HandledBy(b.peer) || assigned.Thread.State != types.ThreadMember || assigned.Thread.Version != current.Version+2 {
		t.Fatalf("assign from the bot: %+v %v", assigned, err)
	}
	if closed := loadTurn(t, b.db, b.tenant, bot.ID); closed.CloseCause != types.TurnCloseTakenOver || closed.ClosedBy != b.owner {
		t.Fatalf("assign must close the bot session as taken over by the owner: %+v", closed)
	}
	// To the member who already handles it: a conflict.
	_, err = assign(b.owner, b.peer, assigned.Thread.Version)
	requirePlainStatus(t, "assign to the handler", err, 409)

	// From one member to another (sale joins Support first): the previous session closes as reassigned.
	if _, err := b.settings.UpdateTeam(ctx, b.tenant, b.owner, support.ID, types.TeamInput{Name: support.Name, MemberIDs: []string{b.peer, b.sale}}); err != nil {
		t.Fatal(err)
	}
	reassigned, err := assign(b.owner, b.sale, assigned.Thread.Version)
	if err != nil || !reassigned.Turn.HandledBy(b.sale) || reassigned.Turn.ID == assigned.Turn.ID {
		t.Fatalf("reassignment: %+v %v", reassigned, err)
	}
	previous := loadTurn(t, b.db, b.tenant, assigned.Turn.ID)
	if previous.Lifecycle != types.TurnClosed || previous.CloseCause != types.TurnCloseReassigned || previous.ClosedBy != b.owner || previous.HandlerMemberID != b.peer {
		t.Fatalf("the previous member's session closes as reassigned and keeps its handler: %+v", previous)
	}
	// The previous handler can no longer act on their old session.
	_, err = b.messaging.SendSimulation(ctx, b.tenant, b.peer, previous.ID, types.MessagingCommand{ExpectedVersion: previous.Version, ContextRevision: previous.ContextRevision, Body: "x", RequestKey: uuid.NewString()})
	requirePlainStatus(t, "previous handler replies", err, 403)
	if faAuditCount(t, b, thread, "messaging.assign") != 2 {
		t.Fatal("assignments must be audited on the thread")
	}
	// A waiting thread can be assigned too.
	waitingThread := b.customer(t, "c2", "alo").ThreadID
	handed := b.claim(t, b.sale, waitingThread)
	b.release(t, b.sale, waitingThread, "")
	fromWaiting, err := b.messaging.AssignThread(ctx, b.tenant, b.owner, waitingThread, types.ThreadAssignInput{ExpectedVersion: b.thread(t, waitingThread).Version, MemberID: b.peer})
	if err != nil || !fromWaiting.Turn.HandledBy(b.peer) || fromWaiting.Turn.ID == handed.Turn.ID {
		t.Fatalf("assign from waiting: %+v %v", fromWaiting, err)
	}
}

func TestThreadReturnToBotAuthorityAndConflicts(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	thread := b.customer(t, "c1", "alo").ThreadID
	ret := func(actor string, version int64) (*types.MessagingConversation, *apperrors.Error) {
		return b.messaging.ReturnThreadToBot(ctx, b.tenant, actor, thread, version)
	}

	// A bot thread is not waiting for or handled by a member.
	_, err := ret(b.owner, b.thread(t, thread).Version)
	requirePlainStatus(t, "return a bot thread", err, 409)

	// A member's session: only its handler or the owner.
	member := b.claim(t, b.sale, thread)
	_, err = ret(b.peer, member.Thread.Version)
	requirePlainStatus(t, "another member returns", err, 403)
	_, err = ret("stranger", member.Thread.Version)
	requirePlainStatus(t, "non-member", err, 403)
	_, err = b.messaging.ReturnThreadToBot(ctx, b.other, b.owner, thread, member.Thread.Version)
	requirePlainStatus(t, "another tenant", err, 404)
	_, err = ret(b.sale, member.Thread.Version-1)
	requireThreadConflict(t, "stale return", err, member.Thread)
	returned, err := ret(b.sale, member.Thread.Version)
	if err != nil || returned.Thread.State != types.ThreadBot || returned.Turn == nil || !returned.Turn.BotSession() || returned.Turn.ID == member.Turn.ID {
		t.Fatalf("return to the bot: %+v %v", returned, err)
	}
	if closed := loadTurn(t, b.db, b.tenant, member.Turn.ID); closed.CloseCause != types.TurnCloseReturnedToBot || closed.ClosedBy != b.sale {
		t.Fatalf("the member's session closes as returned to the bot: %+v", closed)
	}

	// A waiting thread: nobody handles it, so only the owner.
	b.claim(t, b.peer, thread)
	b.release(t, b.peer, thread, "business_review")
	waiting := b.requireThread(t, "released", thread, types.ThreadWaiting, "business_review")
	_, err = ret(b.peer, waiting.Version)
	requirePlainStatus(t, "member returns a waiting thread", err, 403)
	// Without an enabled bot nobody would answer: refused while the bot agent is disabled.
	b.setBot(t, false, true)
	_, err = ret(b.owner, waiting.Version)
	requirePlainStatus(t, "bot off", err, 409)
	b.setBot(t, true, true)
	back, err := ret(b.owner, waiting.Version)
	if err != nil || back.Thread.State != types.ThreadBot || !back.Turn.BotSession() {
		t.Fatalf("owner returns a waiting thread: %+v %v", back, err)
	}
	requireThreadState(t, "returned", back.Thread, types.ThreadBot, "")
	if faAuditCount(t, b, thread, "messaging.return-to-bot") != 2 {
		t.Fatal("returns to the bot must be audited on the thread")
	}

	// A team agent's thread has no bot to return to.
	team := newBotFixture(t, setupTeam)
	teamThread := team.customer(t, "c1", "alo").ThreadID
	team.claim(t, team.sale, teamThread)
	_, err = team.messaging.ReturnThreadToBot(ctx, team.tenant, team.sale, teamThread, team.thread(t, teamThread).Version)
	requirePlainStatus(t, "team agent", err, 409)
}

func TestTurnTransferAuthorityAndConflicts(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	log := newAgentEventLog(t, b)
	thread := b.customer(t, "c1", "alo").ThreadID
	bot := b.turnOf(t, thread)
	transfer := func(actor string, turn types.MessagingTurn, input types.TurnTransferInput) (*types.MessagingConversation, *apperrors.Error) {
		input.ExpectedVersion = turn.Version
		return b.messaging.TransferTurn(ctx, b.tenant, actor, turn.ID, input)
	}
	toTeam := func(reason string) types.TurnTransferInput { return types.TurnTransferInput{To: types.TransferToTeam, Reason: reason} }
	toBot := types.TurnTransferInput{To: types.TransferToBot}

	// Input bounds are checked before anything is read.
	for step, input := range map[string]types.TurnTransferInput{
		"no target":         {},
		"unknown target":    {To: "agent"},
		"reason with bot":   {To: types.TransferToBot, Reason: "staff_handoff"},
		"unknown reason":    {To: types.TransferToTeam, Reason: "bored"},
		"bot handoff only":  {To: types.TransferToTeam, Reason: types.HandoffReasonBotOff},
		"free text reason":  {To: types.TransferToTeam, Reason: "the customer is angry"},
		"empty target name": {To: " "},
	} {
		_, err := transfer(b.sale, bot, input)
		requirePlainStatus(t, step, err, 400)
	}
	if _, err := b.messaging.TransferTurn(ctx, b.tenant, b.sale, bot.ID, types.TurnTransferInput{To: types.TransferToTeam}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("missing version: %v", err)
	}
	_, err := transfer("stranger", bot, toTeam(""))
	requirePlainStatus(t, "non-member", err, 403)
	_, err = b.messaging.TransferTurn(ctx, b.other, b.owner, bot.ID, types.TurnTransferInput{ExpectedVersion: bot.Version, To: types.TransferToTeam})
	requirePlainStatus(t, "another tenant", err, 404)

	// A bot's session is not transferred by people (invariant 1: it is the bot's to hand over); a member takes it over.
	_, err = transfer(b.owner, bot, toTeam(""))
	requirePlainStatus(t, "transfer the bot's session", err, 409)

	member := b.claim(t, b.sale, thread).Turn
	log.names[bot.ID], log.names[member.ID] = "bot1", "m1"
	log.expect(t, "setup", "conversation.assigned bot @bot1", "message.created bot inbound @bot1", "conversation.resolved bot @bot1", "conversation.assigned - @m1")
	_, err = transfer(b.peer, *member, toTeam(""))
	requirePlainStatus(t, "another member transfers", err, 403)
	stale := *member
	stale.Version++
	_, err = transfer(b.sale, stale, toTeam(""))
	requireVersionConflict(t, "stale transfer", err, *member)
	log.expect(t, "refusals emit nothing")

	// Release to the team with a reason: the session closes (released) and the thread waits with that reason.
	released, err := transfer(b.sale, *member, toTeam("business_review"))
	if err != nil || released.Turn == nil || released.Turn.ID != member.ID || released.Turn.CloseCause != types.TurnCloseReleased ||
		released.Turn.HandoffReason != "business_review" || released.Turn.ClosedBy != b.sale {
		t.Fatalf("release: %+v %v", released, err)
	}
	requireThreadState(t, "released", released.Thread, types.ThreadWaiting, "business_review")
	log.expect(t, "release", "conversation.resolved - @m1")
	if faAuditCount(t, b, member.ID, "messaging.handoff") != 1 {
		t.Fatal("a release is audited as a handoff")
	}
	// The released session is closed for good: at its current version a plain conflict, at an older one a version
	// conflict carrying the closed session.
	closed := loadTurn(t, b.db, b.tenant, member.ID)
	_, err = transfer(b.sale, closed, toTeam(""))
	requirePlainStatus(t, "transfer a closed session", err, 409)
	_, err = transfer(b.sale, *member, toBot)
	requireVersionConflict(t, "transfer a closed session at an old version", err, closed)

	// The owner may hand on a member's session too; without a reason it is a staff handoff.
	second := b.claim(t, b.peer, thread).Turn
	byOwner, err := transfer(b.owner, *second, toTeam(""))
	if err != nil || byOwner.Turn.HandoffReason != types.WaitingStaffHandoff || byOwner.Turn.ClosedBy != b.owner {
		t.Fatalf("owner release: %+v %v", byOwner, err)
	}
	requireThreadState(t, "owner release", byOwner.Thread, types.ThreadWaiting, types.WaitingStaffHandoff)

	// To the bot: the member's session closes (returned_to_bot) and a bot session opens, only while the bot is on.
	third := b.claim(t, b.sale, thread).Turn
	b.setBot(t, false, true)
	_, err = transfer(b.sale, *third, toBot)
	requirePlainStatus(t, "bot off", err, 409)
	b.setBot(t, true, true)
	back, err := transfer(b.sale, *third, toBot)
	if err != nil || back.Thread.State != types.ThreadBot || back.Turn == nil || !back.Turn.BotSession() || back.Turn.ID == third.ID {
		t.Fatalf("transfer to the bot: %+v %v", back, err)
	}
	if closed := loadTurn(t, b.db, b.tenant, third.ID); closed.CloseCause != types.TurnCloseReturnedToBot || closed.HandoffReason != "" {
		t.Fatalf("returned session: %+v", closed)
	}

	// A team agent's thread has no bot to go back to.
	team := newBotFixture(t, setupTeam)
	teamThread := team.customer(t, "c1", "alo").ThreadID
	teamSession := team.claim(t, team.sale, teamThread).Turn
	_, err = team.messaging.TransferTurn(ctx, team.tenant, team.sale, teamSession.ID, types.TurnTransferInput{ExpectedVersion: teamSession.Version, To: types.TransferToBot})
	requirePlainStatus(t, "team agent to bot", err, 409)
	// Every session of the thread kept its single handler (design invariant 4).
	for _, row := range faSessions(t, b, thread) {
		if row.Lifecycle == types.TurnClosed && row.LastSeq == nil {
			t.Fatalf("a closed session without its range end: %+v", row)
		}
	}
}

// Send is the handling member's (design 4.6, decision 15: the owner cannot send without taking the conversation). A
// release leaves the member's replies in flight; a manual close cancels the ones not dispatched yet (decision 6).
func TestTurnSendAuthorityReplayAndInFlightSends(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupTeam)
	channels := NewChannelService(repository.NewChannelRepository(b.db), &fakeConnector{pages: []types.ChannelPage{{PageID: "page-a", PageName: "Shop A"}}},
		ChannelSettings{AppID: "app", AllowedOrigins: []string{"http://localhost:3000"}})
	connected, _ := connectPages(t, channels, b.tenant, b.owner, "page-a")
	thread := receiveChannelEvent(t, b.salesFixture, connected[0], "psid-1", "alo").ID
	b.requireThread(t, "setup", thread, types.ThreadWaiting, types.WaitingNewConversation)
	send := func(actor string, turn types.MessagingTurn, key, text string) (*types.MessagingMessage, *apperrors.Error) {
		return b.messaging.SendTurnMessage(ctx, b.tenant, actor, turn.ID, types.TurnSendInput{ExpectedVersion: turn.Version, ClientMessageID: key, Text: text})
	}
	current := b.claim(t, b.sale, thread).Turn

	// Only the handler sends; bounds and a stale version are refused before anything is written.
	for actor, status := range map[string]int{b.peer: 403, b.owner: 403, "stranger": 403} {
		_, err := send(actor, *current, uuid.NewString(), "Dạ")
		requirePlainStatus(t, "send by "+actor, err, status)
	}
	_, err := b.messaging.SendTurnMessage(ctx, b.other, b.owner, current.ID, types.TurnSendInput{ExpectedVersion: current.Version, ClientMessageID: uuid.NewString(), Text: "Dạ"})
	requirePlainStatus(t, "another tenant", err, 404)
	_, err = send(b.sale, *current, uuid.NewString(), " ")
	requirePlainStatus(t, "empty text", err, 400)
	_, err = send(b.sale, *current, "not-a-uuid", "Dạ")
	requirePlainStatus(t, "bad client id", err, 400)
	_, err = b.messaging.SendTurnMessage(ctx, b.tenant, b.sale, current.ID, types.TurnSendInput{ClientMessageID: uuid.NewString(), Text: "Dạ"})
	requirePlainStatus(t, "no version", err, 400)
	stale := *current
	stale.Version++
	_, err = send(b.sale, stale, uuid.NewString(), "Dạ")
	requireVersionConflict(t, "stale send", err, *current)

	// A send records the message and its intent and bumps the version; a retry replays it whatever the version.
	key := uuid.NewString()
	sent, err := send(b.sale, *current, key, "Dạ shop đây ạ")
	if err != nil || sent.DeliveryStatus != types.DeliverySending || sent.ThreadSeq != 2 {
		t.Fatalf("send: %+v %v", sent, err)
	}
	after := b.turnOf(t, thread)
	if after.Version != current.Version+1 || after.ContextRevision != current.ContextRevision+1 {
		t.Fatalf("send must bump the version and context: %+v -> %+v", current, after)
	}
	replay, err := send(b.sale, *current, key, "Dạ shop đây ạ")
	if err != nil || replay.ID != sent.ID {
		t.Fatalf("replay: %+v %v", replay, err)
	}
	_, err = send(b.sale, after, key, "khác")
	requirePlainStatus(t, "reused client id", err, 409)
	if b.turnOf(t, thread).Version != after.Version {
		t.Fatal("replays must not change the session")
	}

	// A release leaves the reply in flight for the connector.
	intentOf := func(message string) messagingmodel.OutboundIntent {
		t.Helper()
		var intent messagingmodel.OutboundIntent
		if err := b.db.Where("tenant_id = ? AND message_id = ?", b.tenant, message).First(&intent).Error; err != nil {
			t.Fatal(err)
		}
		return intent
	}
	b.release(t, b.sale, thread, "")
	if intent := intentOf(sent.ID); intent.Status != types.IntentPending {
		t.Fatalf("a release must not cancel the member's reply: %+v", intent)
	}
	// The released session is closed: sending on it is a conflict, at an older version a version conflict.
	closed := loadTurn(t, b.db, b.tenant, after.ID)
	_, err = send(b.sale, closed, uuid.NewString(), "Dạ")
	requirePlainStatus(t, "send on a closed session", err, 409)
	_, err = send(b.sale, after, uuid.NewString(), "Dạ")
	requireVersionConflict(t, "send on a closed session at an old version", err, closed)

	// A manual close cancels the member's replies not dispatched yet.
	next := b.claim(t, b.peer, thread).Turn
	pending, err := send(b.peer, *next, uuid.NewString(), "Dạ em xem ạ")
	if err != nil {
		t.Fatal(err)
	}
	open := b.turnOf(t, thread)
	if _, err := b.messaging.CloseSession(ctx, b.tenant, b.peer, open.ID, types.SessionInput{ExpectedVersion: open.Version, Outcome: "consulted"}); err != nil {
		t.Fatal(err)
	}
	if intent := intentOf(pending.ID); intent.Status != types.IntentCancelled {
		t.Fatalf("a manual close must cancel the undispatched reply: %+v", intent)
	}
	var event model.DomainEvent
	if err := b.db.Table("conversation_outbox").Where("aggregate_id = ?", intentOf(pending.ID).ID).First(&event).Error; err != nil || event.State != model.DomainEventStateCancelled {
		t.Fatalf("the cancelled reply's outbox event: %+v %v", event, err)
	}
}

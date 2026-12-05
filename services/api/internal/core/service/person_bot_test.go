package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

// Channel routing plan A2 (owner decision 2026-12-04): an inbox may name a bot of any kind; a person bot gets the
// inbox's new conversations assigned to it.
func TestInboxPersonBotTakesNewConversations(t *testing.T) {
	ctx := context.Background()
	f, channels, _ := channelServiceFixture(t)
	b := botFixtureFrom(t, f)
	b.setMode(t, types.ReplyModeAutoSend)
	connected, _ := connectPages(t, channels, f.tenant, f.owner, "page-a", "page-b")
	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	// The fixture adds members directly; give the sale the human agent that joining the tenant creates.
	if err := b.db.Exec(`INSERT INTO agents (id, tenant_id, type, kind, member_id, status, review_policy, created_at, updated_at)
		VALUES (?, ?, 'human', 'person', ?, 'active', 'none', now(), now()) ON CONFLICT ON CONSTRAINT agents_tenant_member_key DO NOTHING`,
		uuid.NewString(), b.tenant, b.sale).Error; err != nil {
		t.Fatal(err)
	}
	person := scanID(t, b, `SELECT id FROM agents WHERE tenant_id = ? AND member_id = ?`, b.tenant, b.sale)
	bot := scanID(t, b, `SELECT b.id FROM bots b WHERE b.tenant_id = ? AND b.is_default`, b.tenant)

	for name, input := range map[string]types.InboxInput{
		"unknown agent":    {Name: "People", FallbackTeamID: team, FirstAgentID: uuid.NewString()},
		"agent and bot id": {Name: "People", FallbackTeamID: team, FirstAgentID: person, BotID: bot},
		"not an id":        {Name: "People", FallbackTeamID: team, FirstAgentID: "x"},
	} {
		if _, err := b.settings.CreateInbox(ctx, b.tenant, b.owner, input); err == nil || err.GetHttpStatus() != 400 {
			t.Fatalf("%s: %v", name, err)
		}
	}
	created, err := b.settings.CreateInbox(ctx, b.tenant, b.owner, types.InboxInput{Name: "People", FallbackTeamID: team, FirstAgentID: person})
	if err != nil || created.Inbox.FirstAgentID != person {
		t.Fatalf("create person inbox: %+v %v", created, err)
	}
	if _, err := b.settings.MoveConnection(ctx, b.tenant, b.owner, created.Inbox.ID, connected[1].ID); err != nil {
		t.Fatal(err)
	}

	// The AI channel stays with the bot; the person channel is assigned to the member straight away.
	onAI := b.turnOf(t, receiveChannelEvent(t, f, connected[0], "psid-ai", "alo").ID)
	onPerson := b.turnOf(t, receiveChannelEvent(t, f, connected[1], "psid-person", "alo").ID)
	if onAI.HandlingState() != "BOT_ACTIVE" {
		t.Fatalf("the AI inbox keeps its bot: %+v", onAI)
	}
	if onPerson.HandlingState() != "STAFF_ACTIVE" || onPerson.AssigneeID == nil || *onPerson.AssigneeID != b.sale || onPerson.NeedsHuman {
		t.Fatalf("the person bot holds the new conversation: %+v", onPerson)
	}
	if agent, inbox, _ := storedAgent(t, b, onPerson.ID); agent != person || inbox != created.Inbox.ID {
		t.Fatalf("stored assignment: agent %s inbox %s", agent, inbox)
	}
	requireNoAssignmentMismatch(t, b, "person bot")

	// A person bot who is no longer active takes nothing: new conversations wait for the team (fail closed).
	if err := b.db.Exec(`UPDATE agents SET status = ? WHERE id = ?`, types.AgentStatusDisabled, person).Error; err != nil {
		t.Fatal(err)
	}
	waiting := b.turnOf(t, receiveChannelEvent(t, f, connected[1], "psid-person-2", "alo").ID)
	if waiting.HandlingState() != "WAITING_STAFF" || waiting.AssigneeID != nil {
		t.Fatalf("an inactive person bot must leave the conversation to the team: %+v", waiting)
	}
	if _, err := b.settings.UpdateInbox(ctx, b.tenant, b.owner, created.Inbox.ID, types.InboxInput{Name: "People", FallbackTeamID: team, FirstAgentID: person}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("an inactive member cannot be named: %v", err)
	}
}

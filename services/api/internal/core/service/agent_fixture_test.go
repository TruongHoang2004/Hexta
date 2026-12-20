package service

import (
	"context"
	"testing"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// tenantAgents makes sure the fixture tenant has its agent defaults (E10: default team, disabled default AI bot with
// its agent, a default team agent) and returns the default bot's agent and the default team's team agent.
func (b botFixture) tenantAgents(t *testing.T) (bot, team types.Agent) {
	t.Helper()
	ctx := context.Background()
	repo := repository.NewMessagingRepository(b.db)
	if err := repo.WithinAgentSettings(ctx, func(r repository.AgentSettingsStore) *apperrors.Error {
		_, err := r.LockDefaultAgent(ctx, b.tenant)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var botAgent, teamAgent string
	if err := b.db.Raw(`SELECT a.id FROM agents a JOIN bots bt ON bt.tenant_id = a.tenant_id AND bt.id = a.bot_id WHERE a.tenant_id = ? AND bt.is_default`, b.tenant).
		Scan(&botAgent).Error; err != nil {
		t.Fatal(err)
	}
	if err := b.db.Raw(`SELECT a.id FROM agents a JOIN teams tm ON tm.tenant_id = a.tenant_id AND tm.id = a.team_id AND tm.is_default
		WHERE a.tenant_id = ? AND a.type = 'team' ORDER BY a.is_default DESC, a.created_at, a.id LIMIT 1`, b.tenant).Scan(&teamAgent).Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{botAgent, teamAgent} {
		agent, err := repo.Agent(ctx, b.tenant, id)
		if err != nil || agent == nil {
			t.Fatalf("agent %s: %v", id, err)
		}
		if agent.Type == types.AgentTypeBot {
			bot = *agent
		} else {
			team = *agent
		}
	}
	return bot, team
}

// setMode expresses a former tenant reply mode with agents (EPIC-013 R3): off makes the default team agent the
// default agent and disables the default bot agent; suggest and auto_send enable the default bot agent (with or
// without review) and make it the default agent, so simulator threads and connections without their own agent go to
// it.
func (b botFixture) setMode(t *testing.T, mode string) {
	t.Helper()
	ctx := context.Background()
	bot, team := b.tenantAgents(t)
	update := func(agent types.Agent, enabled, review, isDefault bool) {
		t.Helper()
		if _, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, agent.ID, types.AgentInput{Name: agent.Name, TeamID: agent.TeamID,
			Enabled: enabled, ReviewRequired: review, InactivityMinutes: agent.InactivityMinutes, Default: isDefault}); err != nil {
			t.Fatalf("set mode %s: %v", mode, err)
		}
	}
	switch mode {
	case types.ReplyModeSuggest:
		update(bot, true, true, true)
	case types.ReplyModeAutoSend:
		update(bot, true, false, true)
	default:
		update(team, true, true, true)
		update(bot, false, true, false)
	}
}

// memberAgent gives a fixture member the human agent that joining the tenant creates (in the default team) and
// returns its ID.
func memberAgent(t *testing.T, b botFixture, member string) string {
	t.Helper()
	_, team := b.tenantAgents(t)
	if err := b.db.Exec(`INSERT INTO agents (id, tenant_id, type, kind, member_id, status, review_policy, team_id, created_at, updated_at)
		VALUES (gen_random_uuid(), ?, 'human', 'person', ?, 'active', 'none', ?, now(), now()) ON CONFLICT ON CONSTRAINT agents_tenant_member_key DO NOTHING`,
		b.tenant, member, team.TeamID).Error; err != nil {
		t.Fatal(err)
	}
	return scanID(t, b, `SELECT id FROM agents WHERE tenant_id = ? AND member_id = ?`, b.tenant, member)
}

// A bot that cannot act leaves the conversation with staff (design invariant 2), here an AI bot whose reply the
// action endpoint refuses (kept from the removed script bot tests).
func TestRefusedBotReplyEndsWithStaff(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeAutoSend)
	b.activeScript(t, "giờ mở cửa", "Dạ shop mở cửa 8h đến 22h ạ")
	b.actions.fail = ErrBotActionRefused
	message := b.customer(t, "refused", "giờ mở cửa")
	b.route(t)
	turn := b.turnOf(t, message.ThreadID)
	if turn.HandlingState() != "WAITING_STAFF" || turn.NeedsHumanReason != "ai_error" {
		t.Fatalf("a refused bot reply must leave the conversation with staff: %+v", turn)
	}
}

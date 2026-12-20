package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// Per-bot AI answer opt-ins (channel routing plan B1). Since the owner decision of 2026-12-06 the opt-ins no longer
// affect sending and need no readiness; the fields keep their structural rules (enabled, no review). Since EPIC-013 R3
// every bot is an AI bot, created with its bot agent.

func botOptIns(t *testing.T, b botFixture, id string) types.Bot {
	t.Helper()
	bot, err := repository.NewMessagingRepository(b.db).Bot(context.Background(), b.tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	return *bot
}

func TestAIAnswerOptInsArePerBot(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotAuto)
	defaultBot := scanID(t, b, `SELECT id FROM bots WHERE tenant_id = ? AND is_default`, b.tenant)

	if bot, err := b.optIn(t, true); err != nil || !bot.AutoSendAnswers {
		t.Fatalf("default bot opt-in: %+v %v", bot, err)
	}
	first := botOptIns(t, b, defaultBot)
	if !first.AutoSendAnswers || first.AutoSendWrittenAnswers {
		t.Fatalf("the default bot carries the opt-in: %+v", first)
	}

	// A new bot agent's bot starts without opt-ins; a later update may set one, with no readiness bar.
	on := true
	team := scanID(t, b, `SELECT id FROM teams WHERE tenant_id = ? AND is_default`, b.tenant)
	agent, err := b.settings.CreateAgent(ctx, b.tenant, b.owner, types.AgentInput{Kind: types.AgentKindBot, Name: "Telegram AI", TeamID: team, Enabled: true})
	if err != nil || agent.Kind != types.AgentKindBot || agent.BotID == "" || agent.Status != types.AgentStatusActive || agent.ReviewPolicy != types.ReviewPolicyNone {
		t.Fatalf("create bot agent: %+v %v", agent, err)
	}
	second := botOptIns(t, b, agent.BotID)
	if second.AutoSendAnswers || second.Name != "Telegram AI" || second.AgentID != agent.ID {
		t.Fatalf("a new bot has no opt-ins: %+v", second)
	}
	if updated, err := b.settings.UpdateBot(ctx, b.tenant, b.owner, second.ID, types.BotInput{Name: second.Name, Enabled: true, AutoSendWrittenAnswers: &on}); err != nil || !updated.AutoSendWrittenAnswers {
		t.Fatalf("an opt-in needs no readiness: %+v %v", updated, err)
	}
	// Only the tenant owner changes a bot.
	if _, err := b.settings.UpdateBot(ctx, b.tenant, b.sale, second.ID, types.BotInput{Name: second.Name, Enabled: true, AutoSendAnswers: &on}); err == nil || err.GetHttpStatus() != 403 {
		t.Fatalf("a member changed a bot's opt-in: %v", err)
	}
	// Opt-ins need the bot enabled without review.
	if _, err := b.settings.UpdateBot(ctx, b.tenant, b.owner, defaultBot, types.BotInput{Name: first.Name, Enabled: true, ReviewRequired: true, AutoSendAnswers: &on}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("an opt-in with review must be refused: %v", err)
	}

	// Saving the bot without naming the opt-ins keeps them; turning review on clears them (a fresh opt-in is needed),
	// through the bot or through its agent.
	if kept, err := b.settings.UpdateBot(ctx, b.tenant, b.owner, defaultBot, types.BotInput{Name: "Shop AI", Enabled: true}); err != nil || !kept.AutoSendAnswers {
		t.Fatalf("an update without opt-ins keeps them: %+v %v", kept, err)
	}
	cleared, err := b.settings.UpdateBot(ctx, b.tenant, b.owner, defaultBot, types.BotInput{Name: "Shop AI", Enabled: true, ReviewRequired: true})
	if err != nil || cleared.AutoSendAnswers || cleared.AutoSendWrittenAnswers {
		t.Fatalf("review clears the opt-ins: %+v %v", cleared, err)
	}
	again, err := b.settings.UpdateBot(ctx, b.tenant, b.owner, defaultBot, types.BotInput{Name: "Shop AI", Enabled: true, AutoSendWrittenAnswers: &on})
	if err != nil || again.AutoSendAnswers || !again.AutoSendWrittenAnswers {
		t.Fatalf("per-bot opt-in: %+v %v", again, err)
	}
	bot, _ := b.tenantAgents(t)
	if bot.Name != "Shop AI" {
		t.Fatalf("the bot agent follows the bot's name: %+v", bot)
	}
	if _, err := b.settings.UpdateAgent(ctx, b.tenant, b.owner, bot.ID, types.AgentInput{Name: bot.Name, TeamID: bot.TeamID, Enabled: true, ReviewRequired: true, Default: true}); err != nil {
		t.Fatal(err)
	}
	if after := botOptIns(t, b, defaultBot); after.AutoSendWrittenAnswers || !after.ReviewRequired {
		t.Fatalf("review on the agent clears the opt-ins: %+v", after)
	}
}

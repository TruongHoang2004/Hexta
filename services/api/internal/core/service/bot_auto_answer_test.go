package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// Per-bot AI answer opt-ins (channel routing plan B1). Since the owner decision of 2026-12-06 the opt-ins no longer
// affect sending and need no readiness; the fields keep their structural rules (AI bot, enabled, no review).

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
	b := newBotFixture(t, types.ReplyModeAutoSend)
	defaultBot := scanID(t, b, `SELECT id FROM bots WHERE tenant_id = ? AND is_default`, b.tenant)

	// The reply-mode facade opts the default inbox's bot (the default bot) in; its readiness is its own answers.
	if view, err := b.optIn(t, true); err != nil || !view.AutoSendAnswers {
		t.Fatalf("facade opt-in: %+v %v", view, err)
	}
	first := botOptIns(t, b, defaultBot)
	if !first.AutoSendAnswers || first.AutoSendWrittenAnswers {
		t.Fatalf("the default bot carries the opt-in and its readiness: %+v", first)
	}

	// A new bot is created without opt-ins (any requested value is ignored); a later update may set one, with no
	// readiness bar.
	on := true
	second, err := b.settings.CreateBot(ctx, b.tenant, b.owner, types.BotInput{Name: "Telegram AI", Brain: types.BotBrainAI, Enabled: true, AutoSendAnswers: &on})
	if err != nil || second.AutoSendAnswers || second.Stats.Reviewed != 0 {
		t.Fatalf("create: %+v %v", second, err)
	}
	if updated, err := b.settings.UpdateBot(ctx, b.tenant, b.owner, second.ID, types.BotInput{Name: second.Name, Enabled: true, AutoSendWrittenAnswers: &on}); err != nil || !updated.AutoSendWrittenAnswers {
		t.Fatalf("an opt-in needs no readiness: %+v %v", updated, err)
	}
	// Opt-ins need the bot enabled without review, and only an AI bot has them.
	if _, err := b.settings.UpdateBot(ctx, b.tenant, b.owner, defaultBot, types.BotInput{Name: first.Name, Enabled: true, ReviewRequired: true, AutoSendAnswers: &on}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("an opt-in with review must be refused: %v", err)
	}
	script, err := b.settings.CreateBot(ctx, b.tenant, b.owner, types.BotInput{Name: "Script", Brain: types.BotBrainScript, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.settings.UpdateBot(ctx, b.tenant, b.owner, script.ID, types.BotInput{Name: script.Name, Enabled: true, AutoSendAnswers: &on}); err == nil || err.GetHttpStatus() != 400 {
		t.Fatalf("a script bot cannot opt in: %v", err)
	}

	// Saving the bot without naming the opt-ins keeps them; turning review on clears them (a fresh opt-in is needed).
	if kept, err := b.settings.UpdateBot(ctx, b.tenant, b.owner, defaultBot, types.BotInput{Name: "Shop AI", Enabled: true}); err != nil || !kept.AutoSendAnswers {
		t.Fatalf("an update without opt-ins keeps them: %+v %v", kept, err)
	}
	cleared, err := b.settings.UpdateBot(ctx, b.tenant, b.owner, defaultBot, types.BotInput{Name: "Shop AI", Enabled: true, ReviewRequired: true})
	if err != nil || cleared.AutoSendAnswers || cleared.AutoSendWrittenAnswers {
		t.Fatalf("review clears the opt-ins: %+v %v", cleared, err)
	}
	if view, _ := b.settings.Get(ctx, b.tenant, b.owner); view.Mode != types.ReplyModeSuggest || view.AutoSendAnswers {
		t.Fatalf("the facade reads the default inbox's bot: %+v", view)
	}
	// The bot's own readiness lets the owner opt it in directly.
	again, err := b.settings.UpdateBot(ctx, b.tenant, b.owner, defaultBot, types.BotInput{Name: "Shop AI", Enabled: true, AutoSendWrittenAnswers: &on})
	if err != nil || again.AutoSendAnswers || !again.AutoSendWrittenAnswers {
		t.Fatalf("per-bot opt-in: %+v %v", again, err)
	}
	if view, _ := b.settings.Get(ctx, b.tenant, b.owner); view.Mode != types.ReplyModeAutoSend || !view.AutoSendWrittenAnswers {
		t.Fatalf("the facade shows the bot's opt-in: %+v", view)
	}
}

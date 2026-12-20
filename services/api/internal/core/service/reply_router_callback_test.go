package service

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

// AI run completion callback (agent conversation migration P8b; since P9b it wakes the bot worker's runs): with the
// callback the worker polls only sparsely; a callback makes the waiting run due at once; the run is still read with
// GetRun.
func TestBotRunCallback(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, setupBotReview)
	b.router.UseRunCallback()
	b.ai.pending = 1 // StartRun reports the run as running
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	turn := b.turnOf(t, message.ThreadID)
	if decided := b.route(t); decided != 0 {
		t.Fatalf("the run is still in progress: %d", decided)
	}
	waiting := botDecisions(t, b, turn.ID)
	if len(waiting) != 1 || waiting[0].Status != types.BotDecisionWaiting || waiting[0].Attempts != 1 {
		t.Fatalf("callback mode polls sparsely: %+v", waiting)
	}
	var due time.Time
	if err := b.db.Raw(`SELECT available_at FROM bot_runtime_decisions WHERE id = ?`, waiting[0].ID).Scan(&due).Error; err != nil || time.Until(due) < 10*time.Second {
		t.Fatalf("next poll in %s", time.Until(due))
	}
	// Unknown runs and other tenants are ignored.
	if err := b.router.Wake(ctx, b.tenant, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if err := b.router.Wake(ctx, b.other, waiting[0].ID); err != nil {
		t.Fatal(err)
	}
	if b.route(t) != 0 {
		t.Fatal("nothing was woken")
	}
	// The callback makes the run due; the next pass reads the result with GetRun and drafts it.
	if err := b.router.Wake(ctx, b.tenant, waiting[0].ID); err != nil {
		t.Fatal(err)
	}
	polled := b.ai.polled
	if decided := b.route(t); decided != 1 || b.ai.polled != polled+1 {
		t.Fatalf("woken run decided through GetRun: decided %d polled %d", decided, b.ai.polled-polled)
	}
	detail := b.detail(t, message.ThreadID)
	if len(detail.Proposals) != 1 || detail.Proposals[0].Proposal.Status != types.ProposalPending {
		t.Fatalf("draft for review: %+v", detail.Proposals)
	}
}

// The timeout holds in callback mode: a run that never ends is cancelled after the sparse fallback attempts and the
// conversation goes to the team.
func TestBotRunCallbackTimeout(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	b.router.UseRunCallback()
	b.ai.pending = 100
	message := b.customer(t, "c1", "alo")
	turn := b.turnOf(t, message.ThreadID)
	for i := 0; i < replyAICallbackAttempts; i++ {
		if err := b.db.Exec(`UPDATE bot_runtime_decisions SET available_at = now() - interval '1 second' WHERE turn_id = ? AND status = 'waiting'`, turn.ID).Error; err != nil {
			t.Fatal(err)
		}
		b.route(t)
	}
	// The bot's session closes (handed_off, ai_error) and the thread waits for its team: never silence.
	b.requireThread(t, "timeout", message.ThreadID, types.ThreadWaiting, "ai_error")
	if after := b.turnOf(t, message.ThreadID); after.ID != turn.ID || after.Open() || after.CloseCause != types.TurnCloseHandedOff || after.HandoffReason != "ai_error" || len(b.ai.cancelled) != 1 {
		t.Fatalf("timeout after %d attempts: %+v cancelled %v", replyAICallbackAttempts, after, b.ai.cancelled)
	}
}

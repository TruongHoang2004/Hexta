package service

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

// AI run completion callback (agent conversation migration P8b): with the callback the router polls only sparsely;
// a callback makes the waiting job due at once and signals the loop; the run is still read with GetRun.
func TestReplyRouterRunCallback(t *testing.T) {
	ctx := context.Background()
	b := newBotFixture(t, types.ReplyModeSuggest)
	b.router.UseRunCallback()
	b.ai.pending = 1 // StartRun reports the run as running
	b.ai.run = types.AIRun{Route: "clarify", Text: "Bạn cần gì ạ?"}
	message := b.customer(t, "c1", "alo")
	turn := b.turnOf(t, message.ThreadID)
	if decided := b.route(t); decided != 0 {
		t.Fatalf("the run is still in progress: %d", decided)
	}
	jobs := b.proposals(t, turn.ID)
	job := jobs[len(jobs)-1]
	if job.Status != types.ProposalRouting || job.Attempts != 1 || time.Until(job.AvailableAt) < 10*time.Second {
		t.Fatalf("callback mode polls sparsely: %+v (due in %s)", job, time.Until(job.AvailableAt))
	}

	// Unknown runs, other tenants and malformed ids are ignored without effect.
	if err := b.router.Wake(ctx, b.tenant, uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if err := b.router.Wake(ctx, b.other, job.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-b.router.Wakeups():
		t.Fatal("nothing was woken")
	default:
	}
	if b.proposals(t, turn.ID)[len(jobs)-1].AvailableAt.Before(time.Now()) {
		t.Fatal("another tenant's callback must not move the job")
	}

	// The callback makes the job due and signals the loop; the next run reads the result with GetRun.
	if err := b.router.Wake(ctx, b.tenant, job.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-b.router.Wakeups():
	default:
		t.Fatal("the loop must be signalled")
	}
	polled := b.ai.polled
	if decided := b.route(t); decided != 1 || b.ai.polled != polled+1 {
		t.Fatalf("woken job decided through GetRun: decided %d polled %d", decided, b.ai.polled-polled)
	}
	detail := b.detail(t, message.ThreadID)
	if len(detail.Proposals) != 1 || detail.Proposals[0].Proposal.Status != types.ProposalPending {
		t.Fatalf("draft for review: %+v", detail.Proposals)
	}
	// A second callback for a decided job does nothing.
	if err := b.router.Wake(ctx, b.tenant, job.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case <-b.router.Wakeups():
		t.Fatal("a decided job is not woken")
	default:
	}
}

// Without a callback the timeout still holds in callback mode: a run that never ends is cancelled after the sparse
// fallback attempts and the turn goes to staff.
func TestReplyRouterRunCallbackTimeout(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	b.router.UseRunCallback()
	b.ai.pending = 100
	message := b.customer(t, "c1", "alo")
	turn := b.turnOf(t, message.ThreadID)
	for i := 0; i < replyAICallbackAttempts; i++ {
		if err := b.db.Exec(`UPDATE messaging_reply_proposals SET available_at = now() - interval '1 second' WHERE turn_id = ? AND status = 'routing'`, turn.ID).Error; err != nil {
			t.Fatal(err)
		}
		b.route(t)
	}
	if after := b.turnOf(t, message.ThreadID); after.HandlingState() != "WAITING_STAFF" || after.NeedsHumanReason != "ai_error" || len(b.ai.cancelled) != 1 {
		t.Fatalf("timeout after %d attempts: %+v cancelled %v", replyAICallbackAttempts, after, b.ai.cancelled)
	}
}

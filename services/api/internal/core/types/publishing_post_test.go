package types

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPostTransitions(t *testing.T) {
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	later, earlier := now.Add(time.Hour), now.Add(-time.Hour)
	editor := ChannelAccess{Role: PublishingRoleEditor, RequireApproval: true}
	free := ChannelAccess{Role: PublishingRoleEditor}
	approver := ChannelAccess{Role: PublishingRoleApprover, RequireApproval: true}
	viewer := ChannelAccess{Role: PublishingRoleViewer}
	start := func(intent string, access ChannelAccess, at *time.Time) Post {
		t.Helper()
		p := Post{Content: "hello", ScheduledAt: at}
		if err := p.Start(intent, access, "author", now); err != nil {
			t.Fatal(intent, access.Role, err)
		}
		return p
	}
	if p := start(PostIntentSchedule, editor, &later); p.Status != PostPendingApproval || p.ApprovedRevision != 0 {
		t.Fatal("editor under approval waits", p)
	}
	if p := start(PostIntentSchedule, free, &later); p.Status != PostScheduled || p.ApprovedRevision != 0 {
		t.Fatal("free editor schedules without an approval", p)
	}
	if p := start(PostIntentSchedule, approver, &earlier); p.Status != PostScheduled || p.ApprovedRevision != 1 || !p.ScheduledAt.Equal(now) {
		t.Fatal("approver schedules; past means now", p)
	}
	if p := start(PostIntentDraft, editor, nil); p.Status != PostDraft {
		t.Fatal("draft", p)
	}
	if err := (&Post{}).Start(PostIntentDraft, viewer, "v", now); !errors.Is(err, ErrPostForbidden) {
		t.Fatal("viewer cannot author", err)
	}
	if err := (&Post{}).Start(PostIntentSchedule, free, "a", now); !errors.Is(err, ErrPostTransition) {
		t.Fatal("scheduling needs a time", err)
	}

	// An approved post goes back to review when an editor changes what it says, not when only the time moves.
	p := start(PostIntentSchedule, approver, &later)
	again := later.Add(time.Hour)
	if err := p.Edit("hello", "", nil, "", false, &again, editor, "e", now); err != nil || p.Status != PostScheduled || p.ApprovedRevision != 1 {
		t.Fatal("time only", p, err)
	}
	if err := p.Edit("changed", "", nil, "", false, &again, editor, "e", now); err != nil || p.Status != PostPendingApproval || p.ApprovedRevision != 0 || p.ContentRevision != 2 {
		t.Fatal("content change needs approval again", p, err)
	}
	if err := p.Review(true, "", editor, "e", now); !errors.Is(err, ErrPostForbidden) {
		t.Fatal("editor cannot approve", err)
	}
	if err := p.Review(false, "fix it", approver, "boss", now); err != nil || p.Status != PostRejected || p.ReviewNote != "fix it" {
		t.Fatal("reject", p, err)
	}
	if err := p.Review(true, "", approver, "boss", now); !errors.Is(err, ErrPostTransition) {
		t.Fatal("already decided", err)
	}
	if err := p.Submit(editor, "e", now); err != nil || p.Status != PostPendingApproval || p.ReviewNote != "" {
		t.Fatal("resubmit", p, err)
	}
	if err := p.Review(true, "", approver, "boss", again.Add(time.Hour)); err != nil || p.Status != PostScheduled || p.ApprovedRevision != 2 || !p.ScheduledAt.Equal(again.Add(time.Hour)) {
		t.Fatal("approving a past due post makes it due now", p, err)
	}

	// A failed post is retried only by giving it a new time.
	failed := Post{Content: "x", Status: PostFailed, ScheduledAt: &earlier, Version: 3, ContentRevision: 1}
	if err := failed.Edit("y", "", nil, "", false, &earlier, free, "e", now); err != nil || failed.Status != PostFailed {
		t.Fatal("content alone stays failed", failed, err)
	}
	if err := failed.Edit("y", "", nil, "", false, &later, free, "e", now); err != nil || failed.Status != PostScheduled {
		t.Fatal("new time", failed, err)
	}

	for _, status := range []string{PostPublishing, PostProcessing, PostPublished, PostUnknown, PostCancelled} {
		busy := Post{Content: "x", Status: status, ScheduledAt: &later}
		if busy.Edit("y", "", nil, "", false, &later, approver, "a", now) == nil || busy.Cancel(approver) == nil || busy.Submit(approver, "a", now) == nil || busy.Review(true, "", approver, "a", now) == nil || busy.Status != status {
			t.Fatal("nothing may change a post that is", status)
		}
	}
}

func TestValidPostContent(t *testing.T) {
	for _, c := range []struct {
		content, link string
		ok            bool
	}{
		{"hi", "", true}, {"", "https://example.com/a", true}, {"  ", "", false}, {"hi", "javascript:alert(1)", false},
		{"hi", "https://user:pw@example.com", false}, {strings.Repeat("a", PostMaxText+1), "", false},
	} {
		if ValidPostContent(c.content, c.link, nil) != c.ok {
			t.Fatal(len(c.content), c.link)
		}
	}
}

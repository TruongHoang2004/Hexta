package service

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

type dispatchFixture struct {
	t          *testing.T
	f          salesFixture
	posts      *PublishingPostService
	dispatcher *PublishingDispatchService
	groups     *PublishingGroupService
	page       string
}

func newDispatchFixture(t *testing.T) dispatchFixture {
	f, channels, _ := channelServiceFixture(t)
	connectPages(t, channels, f.tenant, f.owner, "page-a")
	settings := ChannelSettings{PublishingEnabled: true}
	d := dispatchFixture{t: t, f: f, page: events.ChannelID(f.tenant, types.ChannelPlatformFacebook, "page-a"),
		posts:      NewPublishingPostService(repository.NewPublishingPostRepository(f.db), settings),
		dispatcher: NewPublishingDispatchService(repository.NewPublishingDispatchRepository(f.db), settings),
		groups:     NewPublishingGroupService(repository.NewPublishingGroupRepository(f.db), settings)}
	d.exec("UPDATE channels SET granted_scopes='pages_manage_posts,pages_read_engagement' WHERE id=?", d.page)
	// Other tests share the database: leave nothing else due.
	d.exec("UPDATE publishing_posts SET status='cancelled' WHERE status='scheduled'")
	return d
}

func (d dispatchFixture) exec(query string, args ...any) {
	d.t.Helper()
	if err := d.f.db.Exec(query, args...).Error; err != nil {
		d.t.Fatal(err)
	}
}

func (d dispatchFixture) create(actor string) types.Post {
	d.t.Helper()
	created, err := d.posts.Create(context.Background(), d.f.tenant, actor, NewPost{ChannelIDs: []string{d.page}, Content: "hello",
		Intent: types.PostIntentSchedule, PublishNow: true, ClientRequestID: uuid.NewString()})
	if err != nil {
		d.t.Fatal(err)
	}
	return created[0]
}

func (d dispatchFixture) get(id string) types.Post {
	d.t.Helper()
	post, err := d.posts.Get(context.Background(), d.f.tenant, d.f.owner, id)
	if err != nil {
		d.t.Fatal(err)
	}
	return *post
}

func (d dispatchFixture) dispatch() bool {
	d.t.Helper()
	found, err := d.dispatcher.DispatchOne(context.Background())
	if err != nil {
		d.t.Fatal(err)
	}
	return found
}

func (d dispatchFixture) intents(post string) []publishing.PublishRequested {
	d.t.Helper()
	var payloads []string
	if err := d.f.db.Raw("SELECT payload FROM publishing_outbox WHERE event_type=? AND aggregate_id=? ORDER BY created_at", publishing.PublishRequestedEventType, post).Scan(&payloads).Error; err != nil {
		d.t.Fatal(err)
	}
	result := make([]publishing.PublishRequested, len(payloads))
	for i, p := range payloads {
		if json.Unmarshal([]byte(p), &result[i]) != nil || result[i].Validate() != nil {
			d.t.Fatal("invalid intent", p)
		}
	}
	return result
}

func (d dispatchFixture) report(post types.Post, attempt, status, category string, retry bool) {
	d.t.Helper()
	e := publishing.PublishCompleted{Meta: events.NewMeta(d.f.tenant, post.ID, time.Now()), PostID: post.ID, AttemptID: attempt, ChannelID: post.ChannelID,
		Status: status, ErrorCategory: category, Retryable: retry}
	if status == publishing.StatusPublished {
		e.ExternalPostID = "page-a_1"
	}
	if err := e.Validate(); err != nil {
		d.t.Fatal(err)
	}
	if err := d.dispatcher.ConsumeResult(context.Background(), e); err != nil {
		d.t.Fatal(err)
	}
}

func TestPublishingDispatchSendsOnceAndAppliesTheResult(t *testing.T) {
	d := newDispatchFixture(t)
	post := d.create(d.f.owner)
	// Two dispatchers race for one due post.
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := d.dispatcher.DispatchOne(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	intents := d.intents(post.ID)
	if len(intents) != 1 || intents[0].AccountID != "page-a" || d.get(post.ID).Status != types.PostPublishing {
		t.Fatal("one intent", intents)
	}
	d.report(post, intents[0].AttemptID, publishing.StatusPublished, "", false)
	// A late interim report and a redelivery change nothing.
	d.report(post, intents[0].AttemptID, publishing.StatusProcessing, "", false)
	d.report(post, intents[0].AttemptID, publishing.StatusPublished, "", false)
	got := d.get(post.ID)
	if got.Status != types.PostPublished || got.ExternalPostID != "page-a_1" {
		t.Fatal(got)
	}
}

func TestPublishingRetriesThenFails(t *testing.T) {
	d := newDispatchFixture(t)
	post := d.create(d.f.owner)
	for i := range 4 {
		if !d.dispatch() {
			t.Fatal("not due", i, d.get(post.ID))
		}
		intents := d.intents(post.ID)
		d.report(post, intents[len(intents)-1].AttemptID, publishing.StatusFailed, publishing.ErrorRateLimit, true)
		if i < 3 {
			if got := d.get(post.ID); got.Status != types.PostScheduled || got.RetryAt == nil || d.dispatch() {
				t.Fatal("waits for the retry", got)
			}
			d.exec("UPDATE publishing_posts SET retry_at=now() WHERE id=?", post.ID)
		}
	}
	if got := d.get(post.ID); got.Status != types.PostFailed || len(d.intents(post.ID)) != 4 {
		t.Fatal(got)
	}
	// A person tries again: a new run of attempts.
	got := d.get(post.ID)
	again, err := d.posts.PublishNow(context.Background(), d.f.tenant, d.f.owner, PostVersion{ID: got.ID, Version: got.Version})
	if err != nil || again.Status != types.PostScheduled || again.RetryCount != 0 || !d.dispatch() {
		t.Fatal(again, err)
	}
	// The earlier attempt can no longer change the post.
	d.report(post, d.intents(post.ID)[0].AttemptID, publishing.StatusPublished, "", false)
	if got := d.get(post.ID); got.Status != types.PostPublishing {
		t.Fatal("stale attempt", got)
	}
}

func TestPublishingUnknownIsSettledByAPerson(t *testing.T) {
	d := newDispatchFixture(t)
	ctx := context.Background()
	post := d.create(d.f.owner)
	d.dispatch()
	if err := d.dispatcher.ReapOverdue(ctx); err != nil || d.get(post.ID).Status != types.PostPublishing {
		t.Fatal("not overdue yet", err)
	}
	d.exec("UPDATE publishing_attempts SET expires_at=now()-interval '3 hours' WHERE post_id=?", post.ID)
	if err := d.dispatcher.ReapOverdue(ctx); err != nil {
		t.Fatal(err)
	}
	got := d.get(post.ID)
	if got.Status != types.PostUnknown || got.ErrorCode != "no_result" || d.dispatch() {
		t.Fatal(got)
	}
	_, err := d.posts.PublishNow(ctx, d.f.tenant, d.f.owner, PostVersion{ID: got.ID, Version: got.Version})
	requireSalesStatus(t, err, 409)
	resolved, err := d.posts.Resolve(ctx, d.f.tenant, d.f.owner, PostVersion{ID: got.ID, Version: got.Version}, false, "")
	if err != nil || resolved.Status != types.PostFailed {
		t.Fatal(resolved, err)
	}
}

func TestPublishingDispatchRechecksCurrentState(t *testing.T) {
	for name, c := range map[string]struct {
		change           string
		status, category string
	}{
		"late":         {"UPDATE publishing_posts SET scheduled_at=now()-interval '7 hours' WHERE channel_id=?", types.PostFailed, publishing.ErrorExpired},
		"permission":   {"UPDATE channels SET granted_scopes='' WHERE id=?", types.PostFailed, publishing.ErrorPermissionMissing},
		"disconnected": {"UPDATE messaging_connections SET status='disconnected' WHERE channel_id=?", types.PostFailed, publishing.ErrorChannelInactive},
		"auth expired": {"UPDATE messaging_connections SET status='auth_expired' WHERE channel_id=?", types.PostFailed, publishing.ErrorAuthExpired},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDispatchFixture(t)
			post := d.create(d.f.owner)
			d.exec(c.change, d.page)
			d.dispatch()
			var got struct{ Status, ErrorCategory string }
			d.f.db.Raw("SELECT status,error_category FROM publishing_posts WHERE id=?", post.ID).Scan(&got)
			if got.Status != c.status || got.ErrorCategory != c.category || len(d.intents(post.ID)) != 0 {
				t.Fatal(got)
			}
		})
	}
	t.Run("approval added after scheduling", func(t *testing.T) {
		d := newDispatchFixture(t)
		group := types.PublishingGroupInput{Name: "A", ChannelIDs: []string{d.page}, Members: []types.PublishingGroupMember{{UserID: d.f.sale, Role: types.PublishingRoleEditor}}}
		saved, err := d.groups.Create(context.Background(), d.f.tenant, d.f.owner, group)
		if err != nil {
			t.Fatal(err)
		}
		post := d.create(d.f.sale)
		d.exec("UPDATE publishing_groups SET require_approval=true WHERE id=?", saved.ID)
		d.dispatch()
		if got := d.get(post.ID); got.Status != types.PostPendingApproval || len(d.intents(post.ID)) != 0 {
			t.Fatal(got)
		}
	})
	t.Run("publishing off", func(t *testing.T) {
		d := newDispatchFixture(t)
		post := d.create(d.f.owner)
		off := NewPublishingDispatchService(repository.NewPublishingDispatchRepository(d.f.db), ChannelSettings{})
		if found, err := off.DispatchOne(context.Background()); found || err != nil || d.get(post.ID).Status != types.PostScheduled {
			t.Fatal(found, err)
		}
	})
}

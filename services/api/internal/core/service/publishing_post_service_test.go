package service

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

func TestPublishingPostLifecycle(t *testing.T) {
	f, channels, _ := channelServiceFixture(t)
	ctx := context.Background()
	connectPages(t, channels, f.tenant, f.owner, "page-a", "page-b")
	pageA := events.ChannelID(f.tenant, types.ChannelPlatformFacebook, "page-a")
	pageB := events.ChannelID(f.tenant, types.ChannelPlatformFacebook, "page-b")
	settings := ChannelSettings{PublishingEnabled: true}
	groups := NewPublishingGroupService(repository.NewPublishingGroupRepository(f.db), settings)
	if _, err := groups.Create(ctx, f.tenant, f.owner, types.PublishingGroupInput{Name: "A", RequireApproval: true, ChannelIDs: []string{pageA},
		Members: []types.PublishingGroupMember{{UserID: f.sale, Role: types.PublishingRoleEditor}, {UserID: f.peer, Role: types.PublishingRoleViewer}}}); err != nil {
		t.Fatal(err)
	}
	posts := NewPublishingPostService(repository.NewPublishingPostRepository(f.db), settings)
	later := time.Now().Add(time.Hour)
	request := func(channels ...string) NewPost {
		return NewPost{ChannelIDs: channels, Content: "12.12 sale", Intent: types.PostIntentSchedule, ScheduledAt: &later, ClientRequestID: uuid.NewString()}
	}
	count := func() (n int64) {
		if err := f.db.Raw("SELECT count(*) FROM publishing_posts WHERE tenant_id = ?", f.tenant).Scan(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}

	// A fan-out including a channel the author cannot reach creates nothing.
	_, err := posts.Create(ctx, f.tenant, f.sale, request(pageA, pageB))
	requireSalesStatus(t, err, 403)
	_, err = posts.Create(ctx, f.tenant, f.peer, request(pageA))
	requireSalesStatus(t, err, 403)
	if count() != 0 {
		t.Fatal("nothing may be created", count())
	}

	input := request(pageA)
	created, err := posts.Create(ctx, f.tenant, f.sale, input)
	if err != nil || len(created) != 1 || created[0].Status != types.PostPendingApproval {
		t.Fatal("editor waits for approval", created, err)
	}
	if again, err := posts.Create(ctx, f.tenant, f.sale, input); err != nil || again[0].ID != created[0].ID || count() != 1 {
		t.Fatal("a retried request returns the first post", err)
	}
	reused := input
	reused.ChannelIDs = []string{pageA, pageB}
	_, err = posts.Create(ctx, f.tenant, f.sale, reused)
	requireSalesStatus(t, err, 409)

	both, err := posts.Create(ctx, f.tenant, f.owner, request(pageA, pageB))
	if err != nil || len(both) != 2 || both[0].BatchID == "" || both[0].BatchID != both[1].BatchID || both[0].Status != types.PostScheduled {
		t.Fatal("owner fan-out", both, err)
	}
	if list, _ := posts.List(ctx, f.tenant, f.sale, "", "", nil, nil); len(list) != 2 {
		t.Fatal("member sees only their channel", len(list))
	}
	hidden := both[0]
	if hidden.ChannelID != pageB {
		hidden = both[1]
	}
	_, err = posts.Get(ctx, f.tenant, f.sale, hidden.ID)
	requireSalesStatus(t, err, 404)
	_, err = posts.Get(ctx, f.other, f.owner, hidden.ID)
	requireSalesStatus(t, err, 404)

	waiting := PostVersion{ID: created[0].ID, Version: created[0].Version}
	_, err = posts.Review(ctx, f.tenant, f.sale, []PostVersion{waiting}, true, "")
	requireSalesStatus(t, err, 403)
	// One stale item fails the whole review.
	_, err = posts.Review(ctx, f.tenant, f.owner, []PostVersion{waiting, {ID: hidden.ID, Version: 99}}, true, "")
	requireSalesStatus(t, err, 409)
	if current, _ := posts.Get(ctx, f.tenant, f.owner, waiting.ID); current.Status != types.PostPendingApproval {
		t.Fatal("failed review must change nothing", current.Status)
	}

	// An edit and an approval of the same version race: exactly one wins, so changed text is never approved unseen.
	var wait sync.WaitGroup
	results := make([]bool, 2)
	wait.Add(2)
	go func() {
		defer wait.Done()
		_, err := posts.Edit(ctx, f.tenant, f.sale, waiting, "new text", "", nil, false, &later)
		results[0] = err == nil
	}()
	go func() {
		defer wait.Done()
		_, err := posts.Review(ctx, f.tenant, f.owner, []PostVersion{waiting}, true, "")
		results[1] = err == nil
	}()
	wait.Wait()
	if results[0] == results[1] {
		t.Fatal("exactly one of edit and approve must win", results)
	}
	current, err := posts.Get(ctx, f.tenant, f.owner, waiting.ID)
	if err != nil || (results[1] && (current.Status != types.PostScheduled || current.Content != "12.12 sale")) || (results[0] && current.Status != types.PostPendingApproval) {
		t.Fatal("state after race", current, err)
	}

	cancelled, err := posts.Cancel(ctx, f.tenant, f.owner, PostVersion{ID: current.ID, Version: current.Version})
	if err != nil || cancelled.Status != types.PostCancelled {
		t.Fatal(err)
	}
	_, err = posts.Submit(ctx, f.tenant, f.owner, PostVersion{ID: cancelled.ID, Version: cancelled.Version})
	requireSalesStatus(t, err, 409)

	off := NewPublishingPostService(repository.NewPublishingPostRepository(f.db), ChannelSettings{})
	_, err = off.Create(ctx, f.tenant, f.owner, request(pageA))
	requireSalesStatus(t, err, 403)
	if list, err := off.List(ctx, f.tenant, f.owner, "", "", nil, nil); err != nil || len(list) != 0 {
		t.Fatal("nothing while publishing is off", err)
	}
}

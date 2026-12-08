package service

import (
	"context"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

func TestPublishingBulk(t *testing.T) {
	d := newDispatchFixture(t)
	ctx := context.Background()
	count := func() (n int64) {
		d.f.db.Raw("SELECT count(*) FROM publishing_posts WHERE tenant_id = ? AND status <> 'cancelled'", d.f.tenant).Scan(&n)
		return n
	}
	fixed := time.Now().Add(100 * time.Hour).UTC().Truncate(time.Second)
	input := BulkRequest{ChannelIDs: []string{d.page}, Intent: types.PostIntentSchedule, ClientRequestID: uuid.NewString(),
		Plan:  &types.SchedulePlan{Timezone: "Asia/Ho_Chi_Minh", TimeSlots: []string{"09:00", "18:00"}, AvoidConflicts: true},
		Items: []BulkItem{{Content: "one"}, {Content: "two", ScheduledAt: &fixed}, {Content: "three"}}}
	preview, err := d.posts.PreviewBulk(ctx, d.f.tenant, d.f.owner, input)
	if err != nil || len(preview) != 3 || !preview[1].Explicit || !preview[1].At.Equal(fixed) || !preview[2].At.After(preview[0].At) || count() != 0 {
		t.Fatal(preview, err)
	}
	_, err = d.posts.PreviewBulk(ctx, d.f.tenant, d.f.sale, input)
	requireSalesStatus(t, err, 403)

	// One bad item saves nothing.
	broken := input
	broken.Items = append(append([]BulkItem{}, input.Items...), BulkItem{MediaIDs: []string{uuid.NewString()}})
	if _, err := d.posts.CreateBulk(ctx, d.f.tenant, d.f.owner, broken); err == nil || count() != 0 {
		t.Fatal("partial create", count(), err)
	}
	created, err := d.posts.CreateBulk(ctx, d.f.tenant, d.f.owner, input)
	if err != nil || len(created) != 3 || count() != 3 || created[0].BatchID != created[2].BatchID || !created[0].ScheduledAt.Equal(preview[0].At) {
		t.Fatal(created, err)
	}
	again, err := d.posts.CreateBulk(ctx, d.f.tenant, d.f.owner, input)
	if err != nil || len(again) != 3 || again[0].ID != created[0].ID || count() != 3 {
		t.Fatal("a retried request returns the first posts", err)
	}
	// The next plan steps over the times just taken.
	next := input
	next.Items = []BulkItem{{Content: "four"}}
	later, err := d.posts.PreviewBulk(ctx, d.f.tenant, d.f.owner, next)
	if err != nil || later[0].Skipped == 0 || later[0].At.Equal(preview[0].At) {
		t.Fatal(later, err)
	}
	tooMany := input
	tooMany.Items = make([]BulkItem, types.BulkMaxItems+1)
	_, err = d.posts.CreateBulk(ctx, d.f.tenant, d.f.owner, tooMany)
	requireSalesStatus(t, err, 400)
}

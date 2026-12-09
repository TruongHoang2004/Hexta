package service

import (
	"context"
	"slices"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

// fakePhotos is a media service where every upload is ready unless named in status.
type fakePhotos struct {
	status   map[string]string
	pinned   map[string]bool
	duration map[string]int32
}

func (f *fakePhotos) Media(_ context.Context, _ string, ids, _ []string) (map[string]types.MediaView, error) {
	result := map[string]types.MediaView{}
	for _, id := range ids {
		status := f.status[id]
		if status == "" {
			status = types.MediaReady
		}
		result[id] = types.MediaView{Status: status, DurationMs: f.duration[id]}
	}
	return result, nil
}
func (f *fakePhotos) CreateUpload(context.Context, string, string, string, string, string, int64) (types.MediaUpload, error) {
	return types.MediaUpload{MediaID: uuid.NewString(), PutURL: "https://storage.example/put"}, nil
}
func (f *fakePhotos) CompleteUpload(context.Context, string, string) (types.MediaView, error) {
	return types.MediaView{Status: types.MediaProcessing}, nil
}
func (f *fakePhotos) SetPinned(_ context.Context, _ string, ids []string, pinned bool) (int, error) {
	for _, id := range ids {
		f.pinned[id] = pinned
	}
	return len(ids), nil
}

func TestPublishingPhotos(t *testing.T) {
	d := newDispatchFixture(t)
	ctx := context.Background()
	media := &fakePhotos{status: map[string]string{}, pinned: map[string]bool{}, duration: map[string]int32{}}
	d.posts.WithMedia(media)
	d.dispatcher.WithMedia(media)
	upload := func(actor string) string {
		u, err := d.posts.CreatePhoto(ctx, d.f.tenant, actor, types.AttachmentUploadInput{Filename: "a.jpg", ContentType: "image/jpeg", SizeBytes: 10, ClientUploadID: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		return u.MediaID
	}
	// A member without a channel cannot upload; other files are refused.
	_, err := d.posts.CreatePhoto(ctx, d.f.tenant, d.f.sale, types.AttachmentUploadInput{Filename: "a.jpg", ContentType: "image/jpeg", SizeBytes: 10, ClientUploadID: uuid.NewString()})
	requireSalesStatus(t, err, 403)
	_, err = d.posts.CreatePhoto(ctx, d.f.tenant, d.f.owner, types.AttachmentUploadInput{Filename: "a.pdf", ContentType: "application/pdf", SizeBytes: 10, ClientUploadID: uuid.NewString()})
	requireSalesStatus(t, err, 400)

	first, second := upload(d.f.owner), upload(d.f.owner)
	input := func(link string, ids ...string) NewPost {
		return NewPost{ChannelIDs: []string{d.page}, LinkURL: link, Intent: types.PostIntentSchedule, PublishNow: true, MediaIDs: ids, ClientRequestID: uuid.NewString()}
	}
	_, err = d.posts.Create(ctx, d.f.tenant, d.f.owner, input("https://example.com", first))
	requireSalesStatus(t, err, 400)
	_, err = d.posts.Create(ctx, d.f.tenant, d.f.owner, input("", first, first))
	requireSalesStatus(t, err, 400)
	_, err = d.posts.Create(ctx, d.f.tenant, d.f.owner, input("", uuid.NewString()))
	requireSalesStatus(t, err, 404)
	media.status[second] = types.MediaProcessing
	_, err = d.posts.Create(ctx, d.f.tenant, d.f.owner, input("", first, second))
	requireSalesStatus(t, err, 409)
	delete(media.status, second)

	created, err := d.posts.Create(ctx, d.f.tenant, d.f.owner, input("", second, first))
	if err != nil || !media.pinned[first] || !media.pinned[second] {
		t.Fatal(err, media.pinned)
	}
	post := d.get(created[0].ID)
	if !slices.Equal(post.MediaIDs, []string{second, first}) {
		t.Fatal("order kept", post.MediaIDs)
	}
	// The other tenant sees no thumbnail of it.
	_, err = d.posts.Photos(ctx, d.f.other, d.f.sale, []string{first})
	requireSalesStatus(t, err, 403)
	if got, err := d.posts.Photos(ctx, d.f.tenant, d.f.owner, []string{first, uuid.NewString()}); err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}

	d.dispatch()
	intents := d.intents(post.ID)
	if len(intents) != 1 || intents[0].Format != publishing.FormatAlbum || !slices.Equal(intents[0].MediaIDs, post.MediaIDs) {
		t.Fatal(intents)
	}
	d.exec("UPDATE publishing_uploads SET created_at=now()-interval '2 days' WHERE tenant_id=?", d.f.tenant)
	if err := d.dispatcher.ReleasePhotos(ctx); err != nil || !media.pinned[first] {
		t.Fatal("a publishing post keeps its photos", err)
	}
	d.report(post, intents[0].AttemptID, publishing.StatusPublished, "", false)
	if err := d.dispatcher.ReleasePhotos(ctx); err != nil || media.pinned[first] || media.pinned[second] {
		t.Fatal("published photos are released", err, media.pinned)
	}
}

func TestPublishingVideoAndReel(t *testing.T) {
	d := newDispatchFixture(t)
	ctx := context.Background()
	media := &fakePhotos{status: map[string]string{}, pinned: map[string]bool{}, duration: map[string]int32{}}
	d.posts.WithMedia(media)
	upload := func(contentType string) string {
		u, err := d.posts.CreatePhoto(ctx, d.f.tenant, d.f.owner, types.AttachmentUploadInput{Filename: "f", ContentType: contentType, SizeBytes: 10, ClientUploadID: uuid.NewString()})
		if err != nil {
			t.Fatal(err)
		}
		return u.MediaID
	}
	video, image := upload("video/mp4"), upload("image/png")
	create := func(reel bool, ids ...string) ([]types.Post, int) {
		created, err := d.posts.Create(ctx, d.f.tenant, d.f.owner, NewPost{ChannelIDs: []string{d.page}, Content: "v", Intent: types.PostIntentSchedule,
			PublishNow: true, MediaIDs: ids, Reel: reel, ClientRequestID: uuid.NewString()})
		if err != nil {
			return nil, err.HTTPStatus
		}
		return created, 0
	}
	for name, code := range map[string]int{
		"video with image": func() int { _, c := create(false, video, image); return c }(),
		"reel of an image": func() int { _, c := create(true, image); return c }(),
		"reel without one": func() int { _, c := create(true); return c }(),
	} {
		if code != 400 {
			t.Fatal(name, code)
		}
	}
	media.duration[video] = 120000
	if _, code := create(true, video); code != 400 {
		t.Fatal("a two minute Reel", code)
	}
	for _, reel := range []bool{false, true} {
		media.duration[video] = 30000
		created, code := create(reel, video)
		if code != 0 || created[0].MediaKind != "video" {
			t.Fatal(code)
		}
		d.dispatch()
		want := publishing.FormatVideo
		if reel {
			want = publishing.FormatReel
		}
		if got := d.intents(created[0].ID); len(got) != 1 || got[0].Format != want {
			t.Fatal(got)
		}
	}
}

func TestEditingPhotosNeedsApprovalAgain(t *testing.T) {
	now := newDispatchFixture(t).dispatcher.now()
	later := now.Add(1e12)
	p := types.Post{Status: types.PostScheduled, Content: "x", MediaIDs: []string{"a"}, ScheduledAt: &later, ContentRevision: 1, ApprovedRevision: 1}
	editor := types.ChannelAccess{Role: types.PublishingRoleEditor, RequireApproval: true}
	if err := p.Edit("x", "", []string{"b"}, "image", false, &later, editor, "e", now); err != nil || p.Status != types.PostPendingApproval || p.ContentRevision != 2 {
		t.Fatal(p.Status, err)
	}
}

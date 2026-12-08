package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/google/uuid"
)

func TestPublishingLibrary(t *testing.T) {
	d := newDispatchFixture(t)
	ctx := context.Background()
	media := &fakePhotos{status: map[string]string{}, pinned: map[string]bool{}, duration: map[string]int32{}}
	d.posts.WithMedia(media)
	d.dispatcher.WithMedia(media)
	upload, err := d.posts.CreatePhoto(ctx, d.f.tenant, d.f.owner, types.AttachmentUploadInput{Filename: "a.png", ContentType: "image/png", SizeBytes: 10, ClientUploadID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	item, err := d.posts.CreateLibraryItem(ctx, d.f.tenant, d.f.owner, types.LibraryInput{Title: "100% sale", Content: "original", MediaIDs: []string{upload.MediaID}})
	if err != nil || !media.pinned[upload.MediaID] {
		t.Fatal(err)
	}
	// A member with no channel sees and writes nothing.
	if list, err := d.posts.Library(ctx, d.f.tenant, d.f.sale, false, ""); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	_, err = d.posts.CreateLibraryItem(ctx, d.f.tenant, d.f.sale, types.LibraryInput{Content: "x"})
	requireSalesStatus(t, err, 403)
	if list, err := d.posts.Library(ctx, d.f.tenant, d.f.owner, false, "0% s"); err != nil || len(list) != 1 {
		t.Fatal("search", list, err)
	}
	if list, _ := d.posts.Library(ctx, d.f.tenant, d.f.owner, false, "%x%"); len(list) != 0 {
		t.Fatal("wildcards are literal", list)
	}

	// An editor may copy the item, with its photo uploaded by someone else.
	if _, err := d.groups.Create(ctx, d.f.tenant, d.f.owner, types.PublishingGroupInput{Name: "A", ChannelIDs: []string{d.page},
		Members: []types.PublishingGroupMember{{UserID: d.f.sale, Role: types.PublishingRoleEditor}}}); err != nil {
		t.Fatal(err)
	}
	created, err := d.posts.Create(ctx, d.f.tenant, d.f.sale, NewPost{ChannelIDs: []string{d.page}, Content: item.Content, MediaIDs: item.MediaIDs,
		Intent: types.PostIntentSchedule, PublishNow: true, ClientRequestID: uuid.NewString(), LibraryItemID: item.ID, ArchiveItem: true})
	if err != nil {
		t.Fatal(err)
	}
	edited, err := d.posts.UpdateLibraryItem(ctx, d.f.tenant, d.f.owner, item.ID, item.Version, types.LibraryInput{Title: "t", Content: "changed"})
	if err != nil {
		t.Fatal(err)
	}
	if got := d.get(created[0].ID); got.Content != "original" || len(got.MediaIDs) != 1 {
		t.Fatal("editing an item changed a scheduled post", got)
	}
	_, err = d.posts.UpdateLibraryItem(ctx, d.f.tenant, d.f.owner, item.ID, item.Version, types.LibraryInput{Content: "stale"})
	requireSalesStatus(t, err, 409)

	d.dispatch()
	intent := d.intents(created[0].ID)[0]
	d.report(created[0], intent.AttemptID, publishing.StatusPublished, "", false)
	d.report(created[0], intent.AttemptID, publishing.StatusPublished, "", false)
	archived, err := d.posts.Library(ctx, d.f.tenant, d.f.owner, true, "")
	if err != nil || len(archived) != 1 || archived[0].PublishCount != 1 || archived[0].Version != edited.Version {
		t.Fatal("published once and archived", archived, err)
	}
	_, err = d.posts.Create(ctx, d.f.tenant, d.f.owner, NewPost{ChannelIDs: []string{d.page}, Content: "again", Intent: types.PostIntentDraft,
		ClientRequestID: uuid.NewString(), LibraryItemID: item.ID})
	requireSalesStatus(t, err, 409)
	restored, err := d.posts.RestoreLibraryItem(ctx, d.f.tenant, d.f.owner, item.ID, archived[0].Version)
	if err != nil || restored.ArchivedAt != nil {
		t.Fatal(err)
	}
	if err := d.posts.DeleteLibraryItem(ctx, d.f.tenant, d.f.owner, item.ID, restored.Version); err != nil {
		t.Fatal(err)
	}
	if got := d.get(created[0].ID); got.Content != "original" {
		t.Fatal("posts stay", got)
	}
}

func TestLibraryKeepsItsMediaPinned(t *testing.T) {
	d := newDispatchFixture(t)
	ctx := context.Background()
	media := &fakePhotos{status: map[string]string{}, pinned: map[string]bool{}, duration: map[string]int32{}}
	d.posts.WithMedia(media)
	d.dispatcher.WithMedia(media)
	upload, err := d.posts.CreatePhoto(ctx, d.f.tenant, d.f.owner, types.AttachmentUploadInput{Filename: "a.png", ContentType: "image/png", SizeBytes: 10, ClientUploadID: uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	item, err := d.posts.CreateLibraryItem(ctx, d.f.tenant, d.f.owner, types.LibraryInput{MediaIDs: []string{upload.MediaID}})
	if err != nil {
		t.Fatal(err)
	}
	d.exec("UPDATE publishing_uploads SET created_at=now()-interval '2 days' WHERE tenant_id=?", d.f.tenant)
	if err := d.dispatcher.ReleasePhotos(ctx); err != nil || !media.pinned[upload.MediaID] {
		t.Fatal("released a library photo", err)
	}
	if err := d.posts.DeleteLibraryItem(ctx, d.f.tenant, d.f.owner, item.ID, item.Version); err != nil {
		t.Fatal(err)
	}
	if err := d.dispatcher.ReleasePhotos(ctx); err != nil || media.pinned[upload.MediaID] {
		t.Fatal("kept a deleted item's photo", err)
	}
}

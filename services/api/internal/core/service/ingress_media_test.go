package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/google/uuid"
)

// fakeMediaCatalog records calls and answers from a fixed set of objects.
type fakeMediaCatalog struct {
	objects   map[string]types.MediaView
	fail      bool
	reads     [][]string
	deleted   []string
	uploads   int
	uploadIDs map[string]string
}

func (f *fakeMediaCatalog) Media(_ context.Context, _ string, ids, _ []string) (map[string]types.MediaView, error) {
	f.reads = append(f.reads, append([]string(nil), ids...))
	if f.fail {
		return nil, errors.New("down")
	}
	result := map[string]types.MediaView{}
	for _, id := range ids {
		if view, ok := f.objects[id]; ok {
			result[id] = view
		}
	}
	return result, nil
}

func (f *fakeMediaCatalog) Delete(_ context.Context, _ string, ids []string) error {
	f.deleted = append(f.deleted, ids...)
	return nil
}

// CreateUpload returns one media id per idempotency key, like the media service.
func (f *fakeMediaCatalog) CreateUpload(_ context.Context, _, kind, key, _, _ string, size int64) (types.MediaUpload, error) {
	f.uploads++
	if f.uploadIDs == nil {
		f.uploadIDs = map[string]string{}
	}
	id, ok := f.uploadIDs[key]
	if !ok {
		id = uuid.NewString()
		f.uploadIDs[key] = id
		f.objects[id] = types.MediaView{Status: types.MediaPending, SizeBytes: size}
	}
	return types.MediaUpload{MediaID: id, Kind: kind, PutURL: "https://r2/put", PutHeaders: map[string]string{"Content-Type": "image/jpeg"}, ExpiresAt: time.Now().Add(15 * time.Minute)}, nil
}

func (f *fakeMediaCatalog) CompleteUpload(_ context.Context, _, id string) (types.MediaView, error) {
	view := f.objects[id]
	if view.Status == types.MediaPending {
		view.Status = types.MediaProcessing
		f.objects[id] = view
	}
	return view, nil
}

func TestInboundContentMapsMediaItems(t *testing.T) {
	text := inboundContent(messaging.MessageReceived{Text: "hi"})
	if text.ContentType != types.ContentText || text.Body != "hi" || len(text.Attachments) != 0 {
		t.Fatal("text", text)
	}
	placeholder := inboundContent(messaging.MessageReceived{UnsupportedMedia: []string{"sticker"}})
	if placeholder.ContentType != types.ContentUnsupportedMedia || len(placeholder.MediaKinds) != 1 || len(placeholder.Attachments) != 0 {
		t.Fatal("placeholder", placeholder)
	}
	id := uuid.NewString()
	media := inboundContent(messaging.MessageReceived{UnsupportedMedia: []string{"image", "sticker"}, Media: []messaging.MediaItem{{MediaID: id, Kind: "image"}}})
	if media.ContentType != types.ContentMedia || len(media.MediaKinds) != 2 || len(media.Attachments) != 1 || media.Attachments[0].MediaID != id || media.Attachments[0].Kind != "image" {
		t.Fatal("media", media)
	}
}

func TestResolveMediaDegradesWithoutFailingTheRead(t *testing.T) {
	ready, pending, missing, avatar := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	catalog := &fakeMediaCatalog{objects: map[string]types.MediaView{
		ready:   {Status: types.MediaReady, URLs: map[string]string{types.MediaVariantThumb: "https://r2/thumb"}},
		pending: {Status: types.MediaPending},
		avatar:  {Status: types.MediaReady, URLs: map[string]string{types.MediaVariantThumb: "https://r2/avatar"}},
	}}
	thread := types.MessagingThread{AvatarMediaID: avatar}
	messages := []types.MessagingMessage{{Attachments: []types.MessageAttachment{{MediaID: ready, Kind: "image"}, {MediaID: pending, Kind: "video"}}}, {Attachments: []types.MessageAttachment{{MediaID: missing, Kind: "file"}, {MediaID: ready, Kind: "image"}}}}
	s := (&MessagingQueryService{}).WithMedia(catalog)
	s.resolveMedia(context.Background(), "tenant", []*types.MessagingThread{&thread}, messages)
	if len(catalog.reads) != 1 || len(catalog.reads[0]) != 4 {
		t.Fatal("one deduplicated batch expected", catalog.reads)
	}
	if thread.AvatarURL != "https://r2/avatar" {
		t.Fatal("avatar", thread.AvatarURL)
	}
	if messages[0].Attachments[0].Media.Status != types.MediaReady || messages[0].Attachments[1].Media.Status != types.MediaPending || messages[1].Attachments[0].Media.Status != types.MediaUnavailable {
		t.Fatal("statuses", messages)
	}

	// A failing media service leaves the page readable: unavailable attachments, no avatar URL.
	thread = types.MessagingThread{AvatarMediaID: avatar}
	messages = []types.MessagingMessage{{Attachments: []types.MessageAttachment{{MediaID: ready, Kind: "image"}}}}
	(&MessagingQueryService{}).WithMedia(&fakeMediaCatalog{fail: true}).resolveMedia(context.Background(), "tenant", []*types.MessagingThread{&thread}, messages)
	if thread.AvatarURL != "" || messages[0].Attachments[0].Media.Status != types.MediaUnavailable {
		t.Fatal("degraded read", thread, messages)
	}
	// Without a configured catalog the same holds.
	messages = []types.MessagingMessage{{Attachments: []types.MessageAttachment{{MediaID: ready, Kind: "image"}}}}
	(&MessagingQueryService{}).resolveMedia(context.Background(), "tenant", nil, messages)
	if messages[0].Attachments[0].Media.Status != types.MediaUnavailable {
		t.Fatal("unconfigured", messages)
	}
}

func TestIngressStoresMediaAttachmentsAndAvatar(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	id := uuid.NewString()
	if err := f.db.Exec("INSERT INTO messaging_connections(id,tenant_id,version,platform,account_id,enabled) VALUES(?,?,1,'facebook','page',true)", id, f.tenant).Error; err != nil {
		t.Fatal(err)
	}
	catalog := &fakeMediaCatalog{objects: map[string]types.MediaView{}}
	s := NewIngressService(repository.NewIngressRepository(f.db)).WithMedia(catalog)
	event := func(message string) messaging.MessageReceived {
		return messaging.MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: f.tenant, OccurredAt: time.Now()}, Platform: "facebook", ConnectionID: id, ConnectionVersion: 1, AccountID: "page", ConversationKey: "psid", MessageID: message, SourceIdentity: "message:" + message, Sender: "psid", Recipient: "page", Direction: "inbound", SourceAt: time.Now(), Acquisition: "webhook", Purpose: "live"}
	}
	image, file, avatar1, avatar2 := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	e := event("m1")
	e.UnsupportedMedia = []string{"image", "sticker", "file"}
	e.Media = []messaging.MediaItem{{MediaID: image, Kind: "image"}, {MediaID: file, Kind: "file"}}
	e.SenderAvatarMediaID = avatar1
	if err := s.Consume(ctx, e); err != nil {
		t.Fatal(err)
	}
	// A redelivered event is a duplicate: no second message or attachment rows.
	if err := s.Consume(ctx, e); err != nil {
		t.Fatal(err)
	}
	var message messagingmodel.Message
	if err := f.db.Where("tenant_id = ?", f.tenant).First(&message).Error; err != nil {
		t.Fatal(err)
	}
	if message.ContentType != types.ContentMedia || message.Body != "" {
		t.Fatal("message", message.ContentType)
	}
	var rows []messagingmodel.Attachment
	if err := f.db.Where("tenant_id = ? AND message_id = ?", f.tenant, message.ID).Order("position").Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].MediaID != image || rows[0].Position != 0 || rows[1].MediaID != file || rows[1].Kind != "file" {
		t.Fatal("attachment rows", rows)
	}
	var thread messagingmodel.Thread
	if err := f.db.Where("tenant_id = ?", f.tenant).First(&thread).Error; err != nil {
		t.Fatal(err)
	}
	if thread.AvatarMediaID == nil || *thread.AvatarMediaID != avatar1 || len(catalog.deleted) != 0 {
		t.Fatal("first avatar", thread.AvatarMediaID, catalog.deleted)
	}
	// A message without an avatar never clears it; a new avatar replaces it and the old object is deleted.
	if err := s.Consume(ctx, withText(event("m2"))); err != nil {
		t.Fatal(err)
	}
	next := withText(event("m3"))
	next.SenderAvatarMediaID = avatar2
	if err := s.Consume(ctx, next); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Where("tenant_id = ?", f.tenant).First(&thread).Error; err != nil {
		t.Fatal(err)
	}
	if *thread.AvatarMediaID != avatar2 || len(catalog.deleted) != 1 || catalog.deleted[0] != avatar1 {
		t.Fatal("replaced avatar", *thread.AvatarMediaID, catalog.deleted)
	}

	// The read side returns attachments with resolved media and the avatar URL.
	catalog.objects[image] = types.MediaView{Status: types.MediaReady, URLs: map[string]string{types.MediaVariantFull: "https://r2/full", types.MediaVariantThumb: "https://r2/thumb"}}
	catalog.objects[avatar2] = types.MediaView{Status: types.MediaReady, URLs: map[string]string{types.MediaVariantThumb: "https://r2/avatar"}}
	query := NewMessagingQueryService(repository.NewMessagingRepository(f.db)).WithMedia(catalog)
	detail, err := query.Detail(ctx, f.tenant, f.owner, thread.ID, types.MessagingQuery{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if detail.Conversation.Thread.AvatarURL != "https://r2/avatar" {
		t.Fatal("avatar url", detail.Conversation.Thread.AvatarURL)
	}
	var media *types.MessagingMessage
	for i := range detail.Messages {
		if detail.Messages[i].ContentType == types.ContentMedia {
			media = &detail.Messages[i]
		}
	}
	if media == nil || len(media.Attachments) != 2 || media.Attachments[0].Media.Status != types.MediaReady || media.Attachments[1].Media.Status != types.MediaUnavailable || len(media.MediaKinds) != 3 {
		t.Fatal("detail attachments", media)
	}
	// The avatar reaches the conversation read model through messaging.conversation.changed, and the list resolves it.
	projector := NewConversationProjector(repository.NewConversationViewRepository(f.db))
	for _, row := range conversationEvents(t, f.db, f.tenant) {
		tenant, change, ok := projector.Decode(envelope(t, row))
		if !ok || change == nil {
			t.Fatal("decode conversation change")
		}
		if err := projector.Project(ctx, tenant, *change); err != nil {
			t.Fatal(err)
		}
	}
	page, err := query.Conversations(ctx, f.tenant, f.owner, types.MessagingQuery{Limit: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Thread.AvatarMediaID != avatar2 || page.Items[0].Thread.AvatarURL != "https://r2/avatar" {
		t.Fatal("conversation list avatar", page.Items)
	}
}

func withText(e messaging.MessageReceived) messaging.MessageReceived {
	e.Text = "hi"
	return e
}

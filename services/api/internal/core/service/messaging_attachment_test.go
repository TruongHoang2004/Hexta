//go:build w7apending

package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/google/uuid"
)

func TestAttachmentKindAndLimits(t *testing.T) {
	for contentType, kind := range map[string]string{"image/jpeg": "image", "IMAGE/PNG": "image", "image/svg+xml": "file", "video/mp4": "video", "application/pdf": "file", "": "file"} {
		if got := types.AttachmentKind(contentType); got != kind {
			t.Error(contentType, got)
		}
	}
	if ids, ok := attachmentIDs([]string{uuid.NewString(), uuid.NewString()}); !ok || len(ids) != 2 {
		t.Fatal("valid ids")
	}
	id := uuid.NewString()
	for name, values := range map[string][]string{"duplicate": {id, id}, "not uuid": {"x"}, "too many": make([]string, types.MaxMessageAttachments+1)} {
		if _, ok := attachmentIDs(values); ok {
			t.Error(name)
		}
	}
}

func TestStaffUploadsAndSendsAttachments(t *testing.T) {
	f, channels, _ := telegramFixture(t)
	ctx := context.Background()
	conn, err := channels.ConnectTelegramBot(ctx, f.tenant, f.owner, tgToken)
	if err != nil {
		t.Fatal(err)
	}
	in := NewIngressService(repository.NewIngressRepository(f.db))
	e := messaging.MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: f.tenant, OccurredAt: time.Now()}, Platform: "telegram", ConnectionID: conn.ID, ConnectionVersion: conn.Version, AccountID: "777001", ConversationKey: "4242", MessageID: "7", SourceIdentity: "message:4242:7", Sender: "4242", Recipient: "777001", Direction: "inbound", Text: "Cho xem ảnh", SourceAt: time.Now(), Acquisition: "webhook", Purpose: "live"}
	if err := in.Consume(ctx, e); err != nil {
		t.Fatal(err)
	}
	catalog := &fakeMediaCatalog{objects: map[string]types.MediaView{}}
	m := NewMessagingService(repository.NewMessagingRepository(f.db))
	m.MessagingCommandService.WithMedia(catalog)
	m.MessagingQueryService.WithMedia(catalog)
	page, err := m.Conversations(ctx, f.tenant, f.sale, types.MessagingQuery{Limit: 20})
	if err != nil || len(page.Items) != 1 {
		t.Fatal(err)
	}
	turn, err := m.Command(ctx, f.tenant, f.sale, page.Items[0].Turn.ID, "claim", types.MessagingCommand{ExpectedVersion: page.Items[0].Turn.Version})
	if err != nil {
		t.Fatal(err)
	}
	photo := types.AttachmentUploadInput{Filename: "ao.jpg", ContentType: "image/jpeg", SizeBytes: 2048, ClientUploadID: uuid.NewString()}

	// Only the assigned sale may attach; oversized files are refused before the media service is called.
	_, err = m.CreateAttachment(ctx, f.tenant, f.peer, turn.ID, photo)
	requireSalesStatus(t, err, 403)
	big := photo
	big.SizeBytes, big.ClientUploadID = types.MaxImageBytes+1, uuid.NewString()
	_, err = m.CreateAttachment(ctx, f.tenant, f.sale, turn.ID, big)
	requireSalesStatus(t, err, 413)
	if catalog.uploads != 0 {
		t.Fatal("refused uploads must not reach the media service")
	}
	upload, err := m.CreateAttachment(ctx, f.tenant, f.sale, turn.ID, photo)
	if err != nil || upload.Kind != "image" || upload.PutURL == "" {
		t.Fatal("create upload", err)
	}
	again, err := m.CreateAttachment(ctx, f.tenant, f.sale, turn.ID, photo)
	if err != nil || again.MediaID != upload.MediaID {
		t.Fatal("a retried upload must return the same attachment", err)
	}

	// Another member cannot complete, read or send someone else's upload.
	_, err = m.CompleteAttachment(ctx, f.tenant, f.peer, turn.ID, upload.MediaID)
	requireSalesStatus(t, err, 404)
	_, err = m.Attachment(ctx, f.tenant, f.peer, turn.ID, upload.MediaID)
	requireSalesStatus(t, err, 404)
	completed, err := m.CompleteAttachment(ctx, f.tenant, f.sale, turn.ID, upload.MediaID)
	if err != nil || completed.Media.Status != types.MediaProcessing {
		t.Fatal("complete", err)
	}

	// A processing attachment cannot be sent yet.
	send := types.ChannelSendInput{ClientMessageID: uuid.NewString(), Text: "Mẫu này ạ", Attachments: []string{upload.MediaID}, ExpectedVersion: turn.Version, ContextRevision: turn.ContextRevision}
	_, err = m.SendChannel(ctx, f.tenant, f.sale, turn.ID, send)
	requireSalesStatus(t, err, 409)
	catalog.objects[upload.MediaID] = types.MediaView{Status: types.MediaReady, SizeBytes: 2048, URLs: map[string]string{types.MediaVariantThumb: "https://r2/thumb"}}
	status, err := m.Attachment(ctx, f.tenant, f.sale, turn.ID, upload.MediaID)
	if err != nil || status.Media.Status != types.MediaReady {
		t.Fatal("ready attachment", err)
	}

	first, err := m.SendChannel(ctx, f.tenant, f.sale, turn.ID, send)
	if err != nil || first.ContentType != types.ContentMedia || len(first.Attachments) != 1 || first.Attachments[0].MediaID != upload.MediaID {
		t.Fatal("first part must be the attachment", err, first)
	}
	replay, err := m.SendChannel(ctx, f.tenant, f.sale, turn.ID, send)
	if err != nil || replay.ID != first.ID {
		t.Fatal("a retried send returns the original first message", err)
	}
	var outbound []messagingmodel.Message
	f.db.Where("tenant_id = ? AND direction = 'outbound'", f.tenant).Order("id").Find(&outbound)
	if len(outbound) != 2 || outbound[0].ContentType != types.ContentMedia || outbound[0].Body != "" || outbound[1].Body != "Mẫu này ạ" {
		t.Fatal("one message per part, attachment first", len(outbound))
	}
	var rows []model.DomainEvent
	f.db.Table("conversation_outbox").Where("tenant_id = ? AND event_type = ?", f.tenant, model.DomainEventOutboundIntent).Order("created_at, id").Find(&rows)
	if len(rows) != 2 {
		t.Fatal("one intent per part", len(rows))
	}
	attachments, texts := 0, 0
	for _, row := range rows {
		var intent delivery.SendRequested
		if json.Unmarshal([]byte(row.Payload), &intent) != nil || intent.Validate() != nil {
			t.Fatal("invalid intent payload")
		}
		if intent.Attachment != nil && intent.Attachment.MediaID == upload.MediaID && intent.Attachment.Kind == "image" && intent.Text == "" {
			attachments++
		}
		if intent.Attachment == nil && intent.Text == "Mẫu này ạ" {
			texts++
		}
	}
	if attachments != 1 || texts != 1 {
		t.Fatal("intent payloads", attachments, texts)
	}
	after, _ := repository.NewMessagingRepository(f.db).Turn(ctx, f.tenant, turn.ID)
	if after.Version != turn.Version+1 {
		t.Fatal("one send bumps the turn version once", after.Version, turn.Version)
	}

	// Telegram refuses videos and files over 20 MB by URL; the API says so before sending.
	doc := types.AttachmentUploadInput{Filename: "catalog.pdf", ContentType: "application/pdf", SizeBytes: types.ChannelPlatforms[types.ChannelPlatformTelegram].AttachmentLimits["file"] + 1, ClientUploadID: uuid.NewString()}
	large, err := m.CreateAttachment(ctx, f.tenant, f.sale, turn.ID, doc)
	if err != nil || large.Kind != "file" {
		t.Fatal("file upload", err)
	}
	catalog.objects[large.MediaID] = types.MediaView{Status: types.MediaReady, SizeBytes: doc.SizeBytes}
	_, err = m.SendChannel(ctx, f.tenant, f.sale, turn.ID, types.ChannelSendInput{ClientMessageID: uuid.NewString(), Attachments: []string{large.MediaID}, ExpectedVersion: after.Version, ContextRevision: after.ContextRevision})
	requireSalesStatus(t, err, 409)
	// Neither text nor attachments is invalid.
	_, err = m.SendChannel(ctx, f.tenant, f.sale, turn.ID, types.ChannelSendInput{ClientMessageID: uuid.NewString(), ExpectedVersion: after.Version, ContextRevision: after.ContextRevision})
	requireSalesStatus(t, err, 400)
}

package types

import (
	"errors"
	"strings"
	"time"
)

// Media status values. The media service owns pending..deleted; MediaUnavailable is the API's own value for an
// attachment whose status could not be read (media service unconfigured, down, or the object is unknown).
const (
	MediaPending     = "pending"
	MediaProcessing  = "processing"
	MediaReady       = "ready"
	MediaFailed      = "failed"
	MediaDeleted     = "deleted"
	MediaUnavailable = "unavailable"
)

// Media variant names served by the media service.
const (
	MediaVariantFull     = "full"
	MediaVariantThumb    = "thumb"
	MediaVariantPoster   = "poster"
	MediaVariantOriginal = "original"
)

// MaxMessageAttachments bounds the attachments of one message (the schema's position CHECK).
const MaxMessageAttachments = 10

// MediaView is the media service's current state of one object. URLs (variant name -> presigned GET) are set only
// for ready objects and expire at URLsExpireAt; they are bearer links and must never be logged.
type MediaView struct {
	Status, ContentType, Filename string
	SizeBytes                     int64
	Width, Height, DurationMs     int32
	URLs                          map[string]string
	URLsExpireAt                  *time.Time
}

// MessageAttachment is one stored attachment of a media message. Media is resolved at read time; nil means it was
// not read (for example a realtime push right after ingestion).
type MessageAttachment struct {
	MediaID, Kind string
	Media         *MediaView
}

// Media service failures the API maps to HTTP statuses. Adapters return these (or wrap them) instead of RPC errors.
var (
	ErrMediaUnavailable  = errors.New("media service unavailable")
	ErrMediaTooLarge     = errors.New("media is over the size limit for its kind")
	ErrMediaNotFound     = errors.New("media not found")
	ErrMediaPrecondition = errors.New("media is not in the expected state")
)

// Attachment size limits per kind (the media service enforces the same limits).
const (
	MaxImageBytes = 10 << 20
	MaxVideoBytes = 100 << 20
	MaxFileBytes  = 100 << 20
)

// AttachmentKind derives a staff upload's kind from its declared content type: the image formats the media service
// decodes are images, any video/* is a video, everything else is a file. The media service still types the bytes.
func AttachmentKind(contentType string) string {
	switch ct := strings.ToLower(strings.TrimSpace(contentType)); {
	case ct == "image/jpeg" || ct == "image/png" || ct == "image/webp" || ct == "image/gif":
		return "image"
	case strings.HasPrefix(ct, "video/"):
		return "video"
	}
	return "file"
}

// MaxAttachmentBytes is the size limit of a kind.
func MaxAttachmentBytes(kind string) int64 {
	switch kind {
	case "image":
		return MaxImageBytes
	case "video":
		return MaxVideoBytes
	}
	return MaxFileBytes
}

// AttachmentUploadInput declares one staff upload.
type AttachmentUploadInput struct {
	Filename, ContentType, ClientUploadID string
	SizeBytes                             int64
}

// MediaUpload is a presigned upload: the browser PUTs the bytes to PutURL with PutHeaders before ExpiresAt.
type MediaUpload struct {
	MediaID, Kind, PutURL string
	PutHeaders            map[string]string
	ExpiresAt             time.Time
}

// MessagingUpload binds a staff upload to its uploader and the turn it was created for.
type MessagingUpload struct {
	TenantID, MediaID, TurnID, ActorID, Kind string
	CreatedAt                                time.Time
}

// ErrAIUnavailable is returned when the AI service is not configured.
var ErrAIUnavailable = errors.New("AI service is not configured")

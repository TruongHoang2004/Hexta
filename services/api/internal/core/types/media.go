package types

import "time"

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

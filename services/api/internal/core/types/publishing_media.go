package types

import "time"

// PublishingUpload binds a photo to the person who uploaded it.
type PublishingUpload struct {
	TenantID, MediaID, ActorID string
	Pinned                     bool
	CreatedAt                  time.Time
}

// PublishingPhoto is a photo as the composer and post list show it. URL is a short-lived bearer link, empty until
// the photo is ready.
type PublishingPhoto struct {
	MediaID, Status, URL string
}

package types

import (
	"errors"
	"time"
)

// Reel duration limits, checked when the media service could read the duration.
const (
	ReelMinMillis = 3000
	ReelMaxMillis = 90000
)

// PostMediaKind is the kind a post's media make: up to PostMaxMedia images, or exactly one video. A Reel needs the
// video.
func PostMediaKind(kinds []string, reel bool) (string, error) {
	invalid := errors.New("a post takes up to 10 images or one video; only a video can be a Reel")
	switch {
	case len(kinds) == 0:
		if reel {
			return "", invalid
		}
		return "", nil
	case len(kinds) == 1 && kinds[0] == "video":
		return "video", nil
	case reel:
		return "", invalid
	}
	for _, kind := range kinds {
		if kind != "image" {
			return "", invalid
		}
	}
	return "image", nil
}

// PublishingUpload binds a photo to the person who uploaded it.
type PublishingUpload struct {
	TenantID, MediaID, ActorID, Kind string
	Pinned                           bool
	CreatedAt                        time.Time
}

// PublishingPhoto is a photo as the composer and post list show it. URL is a short-lived bearer link, empty until
// the photo is ready.
type PublishingPhoto struct {
	MediaID, Status, URL string
}

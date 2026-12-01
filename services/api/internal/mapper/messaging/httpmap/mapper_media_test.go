package httpmap

import (
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

func TestAttachmentMapsURLsPerKindOnlyWhenReady(t *testing.T) {
	expires := time.Now().Add(10 * time.Minute)
	urls := map[string]string{types.MediaVariantFull: "full", types.MediaVariantThumb: "thumb", types.MediaVariantPoster: "poster", types.MediaVariantOriginal: "original"}
	ready := &types.MediaView{Status: types.MediaReady, URLs: urls, URLsExpireAt: &expires, Width: 4, Height: 3}
	image := Attachment(types.MessageAttachment{MediaID: "i", Kind: "image", Media: ready})
	if image.URL != "full" || image.ThumbURL != "thumb" || image.PosterURL != "" || image.URLsExpireAt == nil || image.Width != 4 {
		t.Fatal("image", image)
	}
	video := Attachment(types.MessageAttachment{MediaID: "v", Kind: "video", Media: ready})
	if video.URL != "original" || video.PosterURL != "poster" || video.ThumbURL != "" {
		t.Fatal("video", video)
	}
	file := Attachment(types.MessageAttachment{MediaID: "f", Kind: "file", Media: ready})
	if file.URL != "original" || file.ThumbURL != "" || file.PosterURL != "" {
		t.Fatal("file", file)
	}
	failed := Attachment(types.MessageAttachment{MediaID: "x", Kind: "image", Media: &types.MediaView{Status: types.MediaFailed, URLs: urls}})
	if failed.Status != types.MediaFailed || failed.URL != "" || failed.URLsExpireAt != nil {
		t.Fatal("failed media must carry no URL", failed)
	}
	// A realtime push right after ingestion has no resolved media yet.
	if unresolved := Attachment(types.MessageAttachment{MediaID: "p", Kind: "image"}); unresolved.Status != types.MediaPending {
		t.Fatal("unresolved", unresolved)
	}
}

func TestMessageMapsMediaPlaceholderAndAttachments(t *testing.T) {
	media := Message(types.MessagingMessage{ContentType: types.ContentMedia, MediaKinds: []string{"image", "sticker"}, Attachments: []types.MessageAttachment{{MediaID: "i", Kind: "image"}}})
	if media.PlaceholderMeta == nil || len(media.PlaceholderMeta.MediaKinds) != 2 || len(media.Attachments) != 1 {
		t.Fatal("media message", media)
	}
	text := Message(types.MessagingMessage{ContentType: types.ContentText, Body: "hi"})
	if text.PlaceholderMeta != nil || text.Attachments == nil || len(text.Attachments) != 0 {
		t.Fatal("text message must carry an empty attachment list", text)
	}
}

package facebook

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

// publishingSpec: text, link, photo, album, video and Reel posts to a Page.
func publishingSpec() *plugin.PublishingSpec {
	return &plugin.PublishingSpec{Scopes: []string{"pages_manage_posts", "pages_read_engagement"}, Formats: []plugin.FormatSpec{
		{Format: publishing.FormatText, MaxText: publishing.MaxTextRunes},
		{Format: publishing.FormatLink, MaxText: publishing.MaxTextRunes},
		{Format: publishing.FormatPhoto, MaxText: publishing.MaxTextRunes, MinMedia: 1, MaxMedia: 1, MediaKinds: []string{"image"}},
		{Format: publishing.FormatAlbum, MaxText: publishing.MaxTextRunes, MinMedia: 2, MaxMedia: publishing.MaxAlbumMedia, MediaKinds: []string{"image"}},
		{Format: publishing.FormatVideo, MaxText: publishing.MaxTextRunes, MinMedia: 1, MaxMedia: 1, MediaKinds: []string{"video"}},
		{Format: publishing.FormatReel, MaxText: publishing.MaxTextRunes, MinMedia: 1, MaxMedia: 1, MediaKinds: []string{"video"}},
	}}
}

func (FacebookPlugin) Validate(d plugin.PublishDraft) []plugin.PublishIssue {
	issue := func(field, code string) []plugin.PublishIssue {
		return []plugin.PublishIssue{{Field: field, Code: code}}
	}
	var spec *plugin.FormatSpec
	for _, f := range publishingSpec().Formats {
		if f.Format == d.Format {
			spec = &f
		}
	}
	switch {
	case spec == nil:
		return issue("format", "unsupported_format")
	case len(d.Media) < spec.MinMedia || len(d.Media) > spec.MaxMedia:
		return issue("media", "unsupported_media")
	case slices.ContainsFunc(d.Media, func(m plugin.OutboundMedia) bool { return !slices.Contains(spec.MediaKinds, m.Kind) || m.URL == "" }):
		return issue("media", "unsupported_media")
	case utf8.RuneCountInString(d.Text) > publishing.MaxTextRunes:
		return issue("text", "text_too_long")
	case d.Format == publishing.FormatText && strings.TrimSpace(d.Text) == "":
		return issue("text", "text_required")
	case d.Format == publishing.FormatLink && d.LinkURL == "":
		return issue("link_url", "link_required")
	}
	return nil
}

// Prepare uploads an album's photos or a Reel's video unpublished, which shows nothing on the Page; other formats need
// nothing. The state keeps their IDs, never their URLs.
func (g *Graph) Prepare(ctx context.Context, c plugin.PublishCredential, d plugin.PublishDraft, state plugin.PublishState) (plugin.PublishState, time.Duration, error) {
	if d.Format != publishing.FormatAlbum && d.Format != publishing.FormatReel {
		return state, 0, nil
	}
	if state == nil {
		state = plugin.PublishState{}
	}
	if d.Format == publishing.FormatReel {
		return g.uploadReel(ctx, c, d.Media[0].URL, state)
	}
	for i, m := range d.Media {
		key := "photo_" + strconv.Itoa(i)
		if state[key] != "" {
			continue
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := g.post(ctx, c, "photos", url.Values{"url": {m.URL}, "published": {"false"}}, &out); err != nil {
			return state, 0, err
		}
		if out.ID == "" {
			return state, 0, &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "no_photo_id"}
		}
		state[key] = out.ID
	}
	return state, 0, nil
}

// uploadReel opens an upload session and has Meta fetch the file. The session's URL from the response is not used:
// the token only goes to the configured upload host.
func (g *Graph) uploadReel(ctx context.Context, c plugin.PublishCredential, fileURL string, state plugin.PublishState) (plugin.PublishState, time.Duration, error) {
	if state["video_id"] != "" {
		return state, 0, nil
	}
	var session struct {
		VideoID string `json:"video_id"`
	}
	if err := g.post(ctx, c, "video_reels", url.Values{"upload_phase": {"start"}}, &session); err != nil {
		return state, 0, err
	}
	if !validVideoID(session.VideoID) {
		return state, 0, &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "no_video_id"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.UploadURL+"/video-upload/"+g.Version+"/"+session.VideoID, nil)
	if err != nil {
		return state, 0, &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "request"}
	}
	req.Header.Set("Authorization", "OAuth "+c.Token)
	req.Header.Set("file_url", fileURL)
	var out struct {
		Success bool `json:"success"`
	}
	if err := g.slow(req, &out); err != nil {
		return state, 0, err
	}
	if !out.Success {
		return state, 0, &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "upload_refused"}
	}
	state["video_id"] = session.VideoID
	return state, 0, nil
}

// validVideoID keeps a provider value safe to put in a path.
func validVideoID(id string) bool {
	return id != "" && len(id) <= 64 && !strings.ContainsFunc(id, func(r rune) bool { return r < '0' || r > '9' })
}

// slow is do with the time Meta needs to fetch a video.
func (g *Graph) slow(req *http.Request, out any) error {
	client := *g.Client
	client.Timeout = videoTimeout
	patient := *g
	patient.Client = &client
	if err := patient.do(req, out); err != nil {
		return classifyPublishError(err)
	}
	return nil
}

// post sends one form request to a Page edge with publishing error categories.
func (g *Graph) post(ctx context.Context, c plugin.PublishCredential, edge string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint(url.PathEscape(c.AccountID)+"/"+edge), strings.NewReader(form.Encode()))
	if err != nil {
		return &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "request"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if err := g.do(req, out); err != nil {
		return classifyPublishError(err)
	}
	return nil
}

// Commit creates the Page post with one call.
func (g *Graph) Commit(ctx context.Context, c plugin.PublishCredential, d plugin.PublishDraft, state plugin.PublishState) (plugin.PublishResult, error) {
	switch d.Format {
	case publishing.FormatVideo:
		return g.commitVideo(ctx, c, d)
	case publishing.FormatReel:
		return g.commitReel(ctx, c, d, state)
	}
	form, edge := url.Values{}, "feed"
	if d.Text != "" {
		form.Set("message", d.Text)
	}
	switch d.Format {
	case publishing.FormatPhoto:
		edge = "photos"
		form.Set("url", d.Media[0].URL)
	case publishing.FormatAlbum:
		for i := range d.Media {
			id := state["photo_"+strconv.Itoa(i)]
			if id == "" {
				return plugin.PublishResult{}, &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "not_prepared"}
			}
			attached, _ := json.Marshal(map[string]string{"media_fbid": id})
			form.Set("attached_media["+strconv.Itoa(i)+"]", string(attached))
		}
	default:
		if d.LinkURL != "" {
			form.Set("link", d.LinkURL)
		}
	}
	var out struct {
		ID     string `json:"id"`
		PostID string `json:"post_id"`
	}
	if err := g.post(ctx, c, edge, form, &out); err != nil {
		return plugin.PublishResult{}, err
	}
	// A photo answers with its own ID and the ID of the feed post it made.
	id := out.PostID
	if id == "" {
		id = out.ID
	}
	if id == "" {
		return plugin.PublishResult{}, &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "no_post_id", Unknown: true}
	}
	return plugin.PublishResult{ExternalID: id}, nil
}

// videoPoll is how long to wait between status reads of a video Meta is still processing.
const videoPoll = 15 * time.Second

// commitVideo publishes a video Meta downloads itself; it then processes it.
func (g *Graph) commitVideo(ctx context.Context, c plugin.PublishCredential, d plugin.PublishDraft) (plugin.PublishResult, error) {
	form := url.Values{"file_url": {d.Media[0].URL}}
	if d.Text != "" {
		form.Set("description", d.Text)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.VideoURL+"/"+g.Version+"/"+url.PathEscape(c.AccountID)+"/videos", strings.NewReader(form.Encode()))
	if err != nil {
		return plugin.PublishResult{}, &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "request"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	var out struct {
		ID string `json:"id"`
	}
	if err := g.slow(req, &out); err != nil {
		return plugin.PublishResult{}, err
	}
	if !validVideoID(out.ID) {
		return plugin.PublishResult{}, &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "no_post_id", Unknown: true}
	}
	return plugin.PublishResult{State: plugin.PublishState{"video_id": out.ID, "kind": publishing.FormatVideo}, ExternalID: out.ID, Pending: true, RetryAfter: videoPoll}, nil
}

// commitReel makes an uploaded Reel public.
func (g *Graph) commitReel(ctx context.Context, c plugin.PublishCredential, d plugin.PublishDraft, state plugin.PublishState) (plugin.PublishResult, error) {
	id := state["video_id"]
	if id == "" {
		return plugin.PublishResult{}, &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "not_prepared"}
	}
	form := url.Values{"upload_phase": {"finish"}, "video_id": {id}, "video_state": {"PUBLISHED"}}
	if d.Text != "" {
		form.Set("description", d.Text)
	}
	var out struct {
		Success bool `json:"success"`
	}
	if err := g.post(ctx, c, "video_reels", form, &out); err != nil {
		return plugin.PublishResult{}, err
	}
	if !out.Success {
		return plugin.PublishResult{}, &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "not_confirmed", Unknown: true}
	}
	return plugin.PublishResult{State: plugin.PublishState{"video_id": id, "kind": publishing.FormatReel}, ExternalID: id, Pending: true, RetryAfter: videoPoll}, nil
}

// Poll reads a video's processing status. Posts without a video are final when Commit returns.
func (g *Graph) Poll(ctx context.Context, c plugin.PublishCredential, committed plugin.PublishResult) (plugin.PublishResult, error) {
	id := committed.State["video_id"]
	if !validVideoID(id) {
		committed.Pending = false
		return committed, nil
	}
	type phase struct {
		Status        string `json:"status"`
		PublishStatus string `json:"publish_status"`
	}
	var out struct {
		Status struct {
			Video      string `json:"video_status"`
			Uploading  phase  `json:"uploading_phase"`
			Processing phase  `json:"processing_phase"`
			Publishing phase  `json:"publishing_phase"`
		} `json:"status"`
	}
	if err := g.get(ctx, id+"?fields=status", c.Token, &out); err != nil {
		return committed, classifyPublishError(err)
	}
	s := out.Status
	switch {
	case s.Video == "error" || s.Video == "upload_failed" || s.Video == "expired" || s.Uploading.Status == "error" || s.Processing.Status == "error" || s.Publishing.Status == "error":
		return committed, &plugin.ProviderError{Category: publishing.ErrorInvalidContent, Code: "video_processing_failed"}
	// A Reel is done when Meta says it is published; a plain video when it is playable.
	case s.Publishing.PublishStatus == "published", committed.State["kind"] == publishing.FormatVideo && s.Video == "ready":
		committed.Pending = false
		return committed, nil
	}
	committed.Pending, committed.RetryAfter = true, videoPoll
	return committed, nil
}

// classifyPublishError reads the Graph code again with posting meanings: the Send API's categories differ (there,
// 200-299 ends the whole connection and 10 is the reply window).
func classifyPublishError(err error) error {
	var pe *plugin.ProviderError
	// Status 0 means no error response was read; the transport classification stands.
	if !errors.As(err, &pe) || pe.Status == 0 {
		return err
	}
	head, tail, _ := strings.Cut(pe.Code, "/")
	code, _ := strconv.Atoi(head)
	subcode, _ := strconv.Atoi(tail)
	// Video limits: too small or unreadable file, aspect ratio, resolution, duration, frame rate.
	video := func(n int) bool { return n == 382 || n == 6000 || n == 1363040 || (n >= 1363127 && n <= 1363129) }
	out := &plugin.ProviderError{Category: publishing.ErrorTransport, Code: pe.Code, Status: pe.Status}
	switch {
	case pe.Status >= 500 || code == 1 || code == 2:
		// Meta's own failures do not say whether the post was created.
		out.Unknown = true
	case code == 190 || code == 102:
		out.Category = publishing.ErrorAuthExpired
	case code == 10 || (code >= 200 && code < 300):
		out.Category = publishing.ErrorPermissionMissing
	case code == 4 || code == 17 || code == 32 || code == 613 || code == 80001 || pe.Status == http.StatusTooManyRequests:
		out.Category = publishing.ErrorRateLimit
	// 324: Meta could not read the image.
	case code == 100 || code == 324 || code == 368 || code == 506 || video(code) || video(subcode):
		out.Category = publishing.ErrorInvalidContent
	}
	return out
}

var _ plugin.Publisher = FacebookPlugin{}

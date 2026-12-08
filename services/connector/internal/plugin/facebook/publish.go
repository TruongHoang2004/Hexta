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

// publishingSpec: text, link, photo and album posts to a Page.
func publishingSpec() *plugin.PublishingSpec {
	return &plugin.PublishingSpec{Scopes: []string{"pages_manage_posts", "pages_read_engagement"}, Formats: []plugin.FormatSpec{
		{Format: publishing.FormatText, MaxText: publishing.MaxTextRunes},
		{Format: publishing.FormatLink, MaxText: publishing.MaxTextRunes},
		{Format: publishing.FormatPhoto, MaxText: publishing.MaxTextRunes, MinMedia: 1, MaxMedia: 1, MediaKinds: []string{"image"}},
		{Format: publishing.FormatAlbum, MaxText: publishing.MaxTextRunes, MinMedia: 2, MaxMedia: publishing.MaxAlbumMedia, MediaKinds: []string{"image"}},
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
	case slices.ContainsFunc(d.Media, func(m plugin.OutboundMedia) bool { return m.Kind != "image" || m.URL == "" }):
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

// Prepare uploads an album's photos unpublished, which shows nothing on the Page; other formats need nothing. The
// state keeps their IDs, never their URLs.
func (g *Graph) Prepare(ctx context.Context, c plugin.PublishCredential, d plugin.PublishDraft, state plugin.PublishState) (plugin.PublishState, time.Duration, error) {
	if d.Format != publishing.FormatAlbum {
		return state, 0, nil
	}
	if state == nil {
		state = plugin.PublishState{}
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

// Poll is never needed: a feed post is final when Commit returns.
func (g *Graph) Poll(_ context.Context, _ plugin.PublishCredential, committed plugin.PublishResult) (plugin.PublishResult, error) {
	committed.Pending = false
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
	head, _, _ := strings.Cut(pe.Code, "/")
	code, _ := strconv.Atoi(head)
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
	case code == 100 || code == 324 || code == 368 || code == 506:
		out.Category = publishing.ErrorInvalidContent
	}
	return out
}

var _ plugin.Publisher = FacebookPlugin{}

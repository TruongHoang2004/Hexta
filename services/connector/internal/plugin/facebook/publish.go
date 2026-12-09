package facebook

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

// publishingSpec: text and link posts to a Page feed.
func publishingSpec() *plugin.PublishingSpec {
	return &plugin.PublishingSpec{Scopes: []string{"pages_manage_posts", "pages_read_engagement"}, Formats: []plugin.FormatSpec{
		{Format: publishing.FormatText, MaxText: publishing.MaxTextRunes},
		{Format: publishing.FormatLink, MaxText: publishing.MaxTextRunes},
	}}
}

func (FacebookPlugin) Validate(d plugin.PublishDraft) []plugin.PublishIssue {
	issue := func(field, code string) []plugin.PublishIssue {
		return []plugin.PublishIssue{{Field: field, Code: code}}
	}
	switch {
	case d.Format != publishing.FormatText && d.Format != publishing.FormatLink:
		return issue("format", "unsupported_format")
	case len(d.Media) > 0:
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

// Prepare has nothing to do for text and link posts.
func (g *Graph) Prepare(_ context.Context, _ plugin.PublishCredential, _ plugin.PublishDraft, state plugin.PublishState) (plugin.PublishState, time.Duration, error) {
	return state, 0, nil
}

// Commit creates the Page post with one call.
func (g *Graph) Commit(ctx context.Context, c plugin.PublishCredential, d plugin.PublishDraft, _ plugin.PublishState) (plugin.PublishResult, error) {
	form := url.Values{}
	if d.Text != "" {
		form.Set("message", d.Text)
	}
	if d.LinkURL != "" {
		form.Set("link", d.LinkURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint(url.PathEscape(c.AccountID)+"/feed"), strings.NewReader(form.Encode()))
	if err != nil {
		return plugin.PublishResult{}, &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "request"}
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+c.Token)
	var out struct {
		ID string `json:"id"`
	}
	if err := g.do(req, &out); err != nil {
		return plugin.PublishResult{}, classifyPublishError(err)
	}
	if out.ID == "" {
		return plugin.PublishResult{}, &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "no_post_id", Unknown: true}
	}
	return plugin.PublishResult{ExternalID: out.ID}, nil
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
	case code == 100 || code == 368 || code == 506:
		out.Category = publishing.ErrorInvalidContent
	}
	return out
}

var _ plugin.Publisher = FacebookPlugin{}

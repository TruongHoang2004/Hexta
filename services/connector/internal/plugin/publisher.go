package plugin

import (
	"context"
	"time"
)

// PublishDraft is the content of one post for one channel. Media URLs are bearer links: never log them.
type PublishDraft struct {
	Format, Text, LinkURL string
	Media                 []OutboundMedia
	Options               map[string]string
}

// PublishCredential is the account a post goes to. Secret: never log it.
type PublishCredential struct {
	AccountID, Token string
}

// PublishState holds provider identifiers between steps. It is persisted, so it must never hold tokens or URLs.
type PublishState map[string]string

// PublishIssue is a reason a draft cannot be published.
type PublishIssue struct {
	Field, Code string
}

// PublishResult is the outcome of Commit or Poll. Pending means the provider is still processing: Poll again after
// RetryAfter.
type PublishResult struct {
	State      PublishState
	ExternalID string
	Pending    bool
	RetryAfter time.Duration
}

// Publisher posts content in three steps so duplicate safety does not depend on the platform:
//
//   - Prepare may be repeated and creates nothing public. A positive wait means call it again later.
//   - Commit is the single call that creates public content. Callers record that they are about to make it and never
//     repeat it; a ProviderError with Unknown set means the content may exist.
//   - Poll only reads the status of committed content. A ProviderError in the invalid_content category without Unknown
//     means the platform refused the content, so no post exists.
//
// ProviderError categories are those of the shared publishing events.
type Publisher interface {
	Validate(PublishDraft) []PublishIssue
	Prepare(ctx context.Context, c PublishCredential, d PublishDraft, state PublishState) (PublishState, time.Duration, error)
	Commit(ctx context.Context, c PublishCredential, d PublishDraft, state PublishState) (PublishResult, error)
	Poll(ctx context.Context, c PublishCredential, committed PublishResult) (PublishResult, error)
}

package plugin

import (
	"context"
	"time"
)

// AuthKind is how an owner authorizes a platform account.
type AuthKind string

const (
	// AuthOAuthCode: consent screen, then a code exchanged for long-lived account tokens (Facebook Pages).
	AuthOAuthCode AuthKind = "oauth_code"
	// AuthOAuthRefresh: OAuth with expiring access tokens renewed by a refresh token.
	AuthOAuthRefresh AuthKind = "oauth_refresh"
	// AuthStaticToken: the owner pastes a token issued by the platform (Telegram bots).
	AuthStaticToken AuthKind = "static_token"
	// AuthURLToken: the owner gives a platform URL and the connector generates the token (test platform).
	AuthURLToken AuthKind = "url_token"
)

// WebhookScope is how a platform addresses its callbacks.
type WebhookScope string

const (
	WebhookNone WebhookScope = ""
	// WebhookPerApp: one URL for the whole app, signed with the app secret.
	WebhookPerApp WebhookScope = "per_app"
	// WebhookPerChannel: one URL per connection, with its own secret.
	WebhookPerChannel WebhookScope = "per_channel"
)

// MessagingSpec describes a platform's customer messaging.
type MessagingSpec struct {
	Scopes []string `json:"scopes,omitempty"`
	// ReplyWindowSeconds limits replies after the customer's last message; 0 means no limit.
	ReplyWindowSeconds int      `json:"reply_window_seconds,omitempty"`
	MediaKinds         []string `json:"media_kinds,omitempty"`
}

// FormatSpec is one kind of post a platform accepts.
type FormatSpec struct {
	Format     string   `json:"format"`
	MaxText    int      `json:"max_text"`
	MinMedia   int      `json:"min_media"`
	MaxMedia   int      `json:"max_media"`
	MediaKinds []string `json:"media_kinds,omitempty"`
}

// OptionField is a platform-specific post setting the composer must ask for.
type OptionField struct {
	Name     string   `json:"name"`
	Required bool     `json:"required"`
	Values   []string `json:"values,omitempty"`
}

// PublishingSpec describes a platform's posting.
type PublishingSpec struct {
	Scopes  []string      `json:"scopes,omitempty"`
	Formats []FormatSpec  `json:"formats"`
	Options []OptionField `json:"options,omitempty"`
}

// Descriptor declares what a plugin is and can do. NewRegistry refuses a declaration the plugin does not implement.
type Descriptor struct {
	Platform     string       `json:"platform"`
	ChannelKinds []string     `json:"channel_kinds"`
	Auth         AuthKind     `json:"auth"`
	Webhook      WebhookScope `json:"webhook,omitempty"`
	// Fetch: history can be read through Fetcher.
	Fetch      bool            `json:"fetch,omitempty"`
	Messaging  *MessagingSpec  `json:"messaging,omitempty"`
	Publishing *PublishingSpec `json:"publishing,omitempty"`
	// Disabled keeps a platform known (existing connections can still be paused or removed) while every provider call,
	// webhook and send is refused.
	Disabled bool `json:"-"`
}

// Plugin is one platform. Everything beyond the descriptor is an optional interface.
type Plugin interface {
	Describe() Descriptor
}

// App is the platform application shared by all connections of a platform.
type App struct {
	ID          string
	Secret      []byte
	VerifyToken string
}

// AppOwner is a platform reached through one registered application.
type AppOwner interface {
	Application() App
}

// ConnectionConfig is the platform-relevant part of a connection change.
type ConnectionConfig struct {
	AppID, AccountID, OAuthSessionID, BotToken, CredentialRef string
	Enabled, UnsubscribeOnDisable                             bool
}

// ConnectionValidator checks that a connection change carries the fields this platform expects, and no others.
type ConnectionValidator interface {
	ValidConnection(ConnectionConfig) bool
}

// TokenFormat rejects a malformed pasted token before any provider call.
type TokenFormat interface {
	ValidToken(token string) bool
}

// URLInput rejects malformed platform URL input before any provider call.
type URLInput interface {
	ValidInput(rawURL, botID string) bool
}

// URLBotProvisioner is a bot platform reached at a per-connection URL. The credential its BotProvisioner methods take
// is the opaque value NewCredential returns (the URL and a token the connector generated), never a bare token.
type URLBotProvisioner interface {
	BotProvisioner
	// NewCredential checks the platform URL, refusing blocked addresses with ErrInvalidCredential, and returns a fresh
	// credential for botID ("" generates a bot ID) with its bot ID.
	NewCredential(ctx context.Context, rawURL, botID string) (credential, id string, err error)
}

// Inspector reads which permissions a token actually holds for one account; people can decline individual ones.
type Inspector interface {
	Permissions(ctx context.Context, accountID, token string) ([]string, error)
}

// Tokens is an expiring access token and the refresh token that renews it. Secret: never log or return it.
type Tokens struct {
	Access, Refresh string
	AccessExpiresAt time.Time
}

// Refresher renews expiring tokens. A platform may rotate the refresh token, so the result replaces both.
type Refresher interface {
	Refresh(ctx context.Context, current Tokens) (Tokens, error)
}

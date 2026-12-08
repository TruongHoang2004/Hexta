package types

import (
	"errors"
	"sort"
	"strings"
	"time"
)

const (
	ChannelPlatformFacebook = "facebook"
	ChannelPlatformTelegram = "telegram"
	// ChannelPlatformTestPlatform is a bot platform at an owner-supplied URL speaking the Telegram Bot API (the local
	// mock platform behind a tunnel), for load tests. It is listed and connectable only when the server enables it.
	ChannelPlatformTestPlatform = "testplatform"

	// ChannelAppTelegram is the connector app identity shared by all Telegram connections.
	ChannelAppTelegram = "telegram"
	// ChannelAppTestPlatform is the connector app identity shared by all test platform connections.
	ChannelAppTestPlatform = "testplatform"

	ChannelStatusActive       = "active"
	ChannelStatusPaused       = "paused"
	ChannelStatusDisconnected = "disconnected"
	ChannelStatusAuthExpired  = "auth_expired"

	PageAvailable                  = "available"
	PageAlreadyConnectedThisTenant = "already_connected_this_tenant"
	PageOwnedByOtherTenant         = "owned_by_other_tenant"
)

// Connection actions. Every platform supports pause/resume/disconnect; credential rotation is platform specific.
const (
	ChannelActionPause       = "pause"
	ChannelActionResume      = "resume"
	ChannelActionDisconnect  = "disconnect"
	ChannelActionRotateToken = "rotate_token"
)

// How a channel type is connected (channel routing plan C): through the platform's OAuth dialog, or by pasting a
// credential the platform issued.
const (
	ChannelConnectOAuth      = "oauth"
	ChannelConnectCredential = "credential"
	// ChannelConnectURL connects by entering the platform's URL; the connector generates the credential.
	ChannelConnectURL = "url"
)

// ChannelPlatformSpec describes one channel type. Hexta knows channels only (owner decision 2026-12-04): this registry
// is the only place in the API that knows how a type differs (it mirrors the connector plugins, which own the
// platforms); everything else reads it. A tenant may hold any number of connections of any type; adding a type adds
// one entry here plus its connect flow and connector plugin.
type ChannelPlatformSpec struct {
	// DisplayName names the channel type to owners (connect dialog, channel lists).
	DisplayName string
	// Icon is the web icon key of the type.
	Icon string
	// ThreadName is the inbox display name of the type's threads.
	ThreadName string
	// Connect is how a connection is made (ChannelConnectOAuth, ChannelConnectCredential or ChannelConnectURL).
	Connect string
	// CredentialLabel names the credential of a credential or URL connect.
	CredentialLabel string
	// ConnectorApp is the fixed connector app identity of the type; empty uses the configured OAuth app ID.
	ConnectorApp string
	// AuthExpiredMessage is the owner-facing reason shown when the platform rejects the stored credential.
	AuthExpiredMessage string
	// CredentialRejectedMessage is the public error when the platform rejects a credential during a change.
	CredentialRejectedMessage string
	// RotatesCredential reports whether a connection can replace its credential in place (rotate_token).
	RotatesCredential bool
	// AttachmentLimits caps the size in bytes of a staff attachment by media kind (absent: no channel limit).
	AttachmentLimits map[string]int64
	// PublishingScopes are the permissions posting needs; empty means the type cannot publish.
	PublishingScopes []string
	// TestOnly types are listed and connectable only when the server enables them (TEST_PLATFORM_ENABLED); existing
	// connections stay readable and can be paused or disconnected either way.
	TestOnly bool
}

// ChannelPlatforms is the registry of supported channel types.
var ChannelPlatforms = map[string]ChannelPlatformSpec{
	ChannelPlatformFacebook: {DisplayName: "Facebook Page", Icon: "messenger", ThreadName: "Facebook Messenger", Connect: ChannelConnectOAuth,
		AuthExpiredMessage:        "Facebook authorization expired or was revoked; reconnect the Page",
		CredentialRejectedMessage: "facebook authorization expired; connect again",
		PublishingScopes:          []string{"pages_manage_posts", "pages_read_engagement"}},
	ChannelPlatformTelegram: {DisplayName: "Telegram", Icon: "telegram", ThreadName: "Telegram", Connect: ChannelConnectCredential,
		CredentialLabel: "Bot token (BotFather)", ConnectorApp: ChannelAppTelegram,
		AuthExpiredMessage:        "Telegram rejected the Bot Token (revoked or invalid); rotate the token",
		CredentialRejectedMessage: "telegram rejected the bot token; rotate the token", RotatesCredential: true,
		// The Bot API limit for a video or file sent by URL.
		AttachmentLimits: map[string]int64{"video": 20 << 20, "file": 20 << 20}},
	ChannelPlatformTestPlatform: {DisplayName: "Test platform", Icon: "testplatform", ThreadName: "Test platform", Connect: ChannelConnectURL,
		CredentialLabel: "Platform URL", ConnectorApp: ChannelAppTestPlatform,
		AuthExpiredMessage:        "The test platform URL is no longer accepted; change the URL",
		CredentialRejectedMessage: "the test platform URL was refused or did not answer as a test platform; check the URL", RotatesCredential: true,
		AttachmentLimits: map[string]int64{"video": 20 << 20, "file": 20 << 20}, TestOnly: true},
}

// ChannelType is one registry entry with its key, as clients list them.
type ChannelType struct {
	Type string
	ChannelPlatformSpec
}

// ChannelTypes lists the registry ordered by key.
func ChannelTypes() []ChannelType {
	keys := make([]string, 0, len(ChannelPlatforms))
	for key := range ChannelPlatforms {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]ChannelType, len(keys))
	for i, key := range keys {
		result[i] = ChannelType{Type: key, ChannelPlatformSpec: ChannelPlatforms[key]}
	}
	return result
}

// ChannelThreadNames are the inbox display names of real channel threads, keyed by platform. A thread whose external
// key starts with "<platform>:" belongs to that channel and cannot be written through the simulator.
var ChannelThreadNames = func() map[string]string {
	names := make(map[string]string, len(ChannelPlatforms))
	for platform, spec := range ChannelPlatforms {
		names[platform] = spec.ThreadName
	}
	return names
}()

// ChannelConnectionActions lists the actions an owner may apply to a connection in its current state.
func ChannelConnectionActions(c ChannelConnection) []string {
	spec, ok := ChannelPlatforms[c.Platform]
	if !ok || c.Status == ChannelStatusDisconnected {
		return []string{}
	}
	actions := []string{}
	switch c.Status {
	case ChannelStatusActive, ChannelStatusAuthExpired:
		actions = append(actions, ChannelActionPause)
	case ChannelStatusPaused:
		actions = append(actions, ChannelActionResume)
	}
	if spec.RotatesCredential {
		actions = append(actions, ChannelActionRotateToken)
	}
	return append(actions, ChannelActionDisconnect)
}

// ChannelThreadPlatform returns the platform of a real channel thread key, or "" for simulator threads.
func ChannelThreadPlatform(externalKey string) string {
	platform, _, found := strings.Cut(externalKey, ":")
	if _, ok := ChannelThreadNames[platform]; found && ok {
		return platform
	}
	return ""
}

// ChannelConnection is the API-owned authority mirror of a provider account binding (1 Page/Bot = 1 tenant).
// AccountUsername is the Telegram @bot_username; credentials are never part of this value.
type ChannelConnection struct {
	ID, TenantID, Platform, AccountID, AccountName, AccountUsername, Status string
	Version                                                                 int64
	Enabled                                                                 bool
	LastErrorCode, LastErrorMessage                                         string
	UpdatedAt                                                               time.Time
	// Publishing is PublishingActive or PublishingNotGranted; empty when the type cannot publish or publishing is off.
	Publishing string
}

// Posting access of a channel, independent of its messaging status.
const (
	PublishingActive     = "active"
	PublishingNotGranted = "not_granted"
)

type ChannelPage struct {
	PageID, PageName, Availability string
}

// ChannelOAuthState is a single-use, owner-bound OAuth flow. Only the state hash is stored.
type ChannelOAuthState struct {
	ID, TenantID, ActorID, Platform, StateHash, RedirectURI string
	ExpiresAt, CreatedAt                                    time.Time
	ConsumedAt, SessionExpiresAt                            *time.Time
	OAuthSessionID                                          string
	Pages                                                   []ChannelPage
}

type ChannelOAuthStart struct {
	AuthURL   string
	ExpiresAt time.Time
}

type ChannelOAuthPages struct {
	TenantID, OAuthSessionID string
	ExpiresAt                time.Time
	Pages                    []ChannelPage
}

// ConnectorExchange is the connector's OAuth exchange result; Page tokens never leave the connector.
type ConnectorExchange struct {
	OAuthSessionID string
	ExpiresAt      time.Time
	Pages          []ChannelPage
}

// ConnectorConnection is trusted machine configuration sent to the connector after API authorization.
type ConnectorConnection struct {
	ID, TenantID, Platform, AccountID, AppID string
	Version                                  int64
	Enabled                                  bool
	OAuthSessionID                           string
	UnsubscribeOnDisable                     bool
	// BotToken is a raw Telegram Bot Token on connect/rotate only; it is forwarded to the connector, never stored.
	BotToken string
}

// TelegramBot is a bot identity verified by the connector with getMe.
type TelegramBot struct {
	ID, DisplayName, Username string
}

// TestPlatformBot is a test platform bot verified by the connector with getMe. SessionID names the connector session
// that holds its URL and generated token, sealed; neither crosses into the API.
type TestPlatformBot struct {
	ID, DisplayName, Username, SessionID string
}

type ConnectorUpsertResult struct {
	ID         string
	Version    int64
	Enabled    bool
	Subscribed bool
	// Scopes are a newly authorized token's permissions; empty when unknown.
	Scopes []string
}

// Connector adapter failures, mapped by services to safe public errors.
var (
	ErrConnectorUnavailable = errors.New("channel connector unavailable")
	ErrConnectorCredential  = errors.New("channel credential unavailable")
	ErrConnectorProvider    = errors.New("channel provider unavailable")
	ErrConnectorConflict    = errors.New("channel configuration conflict")
)

// Outbound delivery values. Message delivery_status follows the intent: sending until a result arrives.
const (
	DeliveryReceived = "received"
	DeliverySending  = "sending"
	DeliverySent     = "sent"
	DeliveryFailed   = "failed"
	DeliveryUnknown  = "unknown"

	IntentPending   = "pending"
	IntentCancelled = "cancelled"

	ContentText             = "text"
	ContentUnsupportedMedia = "unsupported_media"
	// ContentMedia is a message whose attachments are stored by the media service.
	ContentMedia = "media"
)

type ChannelSendInput struct {
	ClientMessageID, Text string
	// Attachments are media ids of the actor's ready uploads on this turn, sent one message each before the text.
	Attachments                      []string
	ExpectedVersion, ContextRevision int64
}

type OutboundIntent struct {
	ID, TenantID, ConnectionID, MessageID, ClientMessageID, RequestHash, RecipientID, Status string
	ErrorCategory, ErrorCode                                                                 string
	CreatedAt, UpdatedAt                                                                     time.Time
}

type OutboundAttempt struct {
	ID, TenantID, IntentID, Status, ProviderMessageID string
	ConnectionVersion                                 int64
	CreatedAt                                         time.Time
	CompletedAt                                       *time.Time
}

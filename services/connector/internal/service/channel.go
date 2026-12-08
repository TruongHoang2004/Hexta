package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/google/uuid"
)

// OAuthSessionTTL bounds how long exchanged Page tokens stay staged before an owner must re-consent.
const OAuthSessionTTL = 10 * time.Minute

var (
	ErrConflict          = errors.New("configuration conflict")
	ErrCredential        = errors.New("credential unavailable")
	ErrProvider          = errors.New("provider unavailable")
	ErrSessionNotFound   = errors.New("oauth session not found")
	ErrConnectionMissing = errors.New("connection not found")
	ErrUnavailable       = errors.New("platform not configured")
)

// Sealed is an encrypted credential and the key version that sealed it.
type Sealed struct {
	Ciphertext []byte
	KeyVersion int
}

// CredentialChange describes the credential effect of a connection upsert: keep, replace or wipe.
// WebhookSecret is sealed with Set's key version and is replaced or wiped together with it.
type CredentialChange struct {
	Set           *Sealed
	WebhookSecret []byte
	Wipe          bool
}

type Sealer interface {
	Seal(plain, associated []byte) ([]byte, error)
	Open(sealed []byte, version int, associated []byte) ([]byte, error)
}

type ChannelStore interface {
	SaveOAuthSession(ctx context.Context, id, app string, sealed Sealed, expires, now time.Time) error
	OAuthSession(ctx context.Context, id, app string, now time.Time) (Sealed, error)
	PutConnection(ctx context.Context, c Connection, credential CredentialChange) error
	ConnectionCredential(ctx context.Context, id string) (Connection, *Sealed, error)
	// SaveGrantScopes records what the connection's current token may do.
	SaveGrantScopes(ctx context.Context, connectionID string, scopes []string) error
	// ConnectionSecret returns the sealed webhook secret, or nil when none is stored.
	ConnectionSecret(ctx context.Context, id string) (Connection, *Sealed, error)
}

type ExchangedPage struct {
	PageID   string `json:"page_id"`
	PageName string `json:"page_name"`
}
type OAuthSession struct {
	OAuthSessionID string          `json:"oauth_session_id"`
	ExpiresAt      time.Time       `json:"expires_at"`
	Pages          []ExchangedPage `json:"pages"`
}
type UpsertResult struct {
	ID         string `json:"id"`
	Version    int64  `json:"version"`
	Enabled    bool   `json:"enabled"`
	Subscribed bool   `json:"subscribed"`
	// Scopes are the permissions of a newly authorized token; absent when none was authorized or they cannot be read.
	Scopes []string `json:"scopes,omitempty"`
}

// ChannelService owns provider credentials. It never decides tenant authority: the API sends trusted,
// already-authorized connection configuration through the machine endpoint. Provider behavior comes from the plugin
// of the connection's platform.
type ChannelService struct {
	Store     ChannelStore
	Platforms *plugin.Registry
	Sealer    Sealer
	KeyVer    int
	Now       func() time.Time
	// WebhookBase is the public HTTPS origin per-connection webhooks are registered under; bot platforms need it.
	WebhookBase string
}

// TestPlatformSession is a verified test platform bot whose credential is staged, sealed, for TTL; only identities
// leave the connector.
type TestPlatformSession struct {
	OAuthSessionID string    `json:"oauth_session_id"`
	ExpiresAt      time.Time `json:"expires_at"`
	BotID          string    `json:"bot_id"`
	DisplayName    string    `json:"display_name"`
	Username       string    `json:"username"`
}

// stagedBot is the sealed payload of a test platform session.
type stagedBot struct {
	BotID      string `json:"bot_id"`
	Credential string `json:"credential"`
}

func (s *ChannelService) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func sessionAD(id string) []byte    { return []byte("oauth_session:" + id) }
func connectionAD(id string) []byte { return []byte("connection:" + id) }
func webhookAD(id string) []byte    { return []byte("webhook_secret:" + id) }

// Exchange stages Page tokens encrypted for a short TTL and returns only Page identities.
func (s *ChannelService) Exchange(ctx context.Context, platform, code, redirectURI string) (OAuthSession, error) {
	provider, err := s.Platforms.Provisioner(platform)
	if err != nil {
		return OAuthSession{}, ErrUnavailable
	}
	pages, err := provider.ExchangeCode(ctx, code, redirectURI)
	if err != nil {
		return OAuthSession{}, ErrProvider
	}
	plain, err := json.Marshal(pages)
	if err != nil {
		return OAuthSession{}, ErrCredential
	}
	id := uuid.NewString()
	sealed, err := s.Sealer.Seal(plain, sessionAD(id))
	if err != nil {
		return OAuthSession{}, ErrCredential
	}
	now := s.now()
	result := OAuthSession{OAuthSessionID: id, ExpiresAt: now.Add(OAuthSessionTTL), Pages: make([]ExchangedPage, len(pages))}
	if err := s.Store.SaveOAuthSession(ctx, id, s.Platforms.Application(platform).ID, Sealed{sealed, s.KeyVer}, result.ExpiresAt, now); err != nil {
		return OAuthSession{}, err
	}
	for i, p := range pages {
		result.Pages[i] = ExchangedPage{PageID: p.ID, PageName: p.Name}
	}
	return result, nil
}

func (s *ChannelService) sessionToken(ctx context.Context, platform, session, account string) (string, error) {
	sealed, err := s.Store.OAuthSession(ctx, session, s.Platforms.Application(platform).ID, s.now())
	if err != nil {
		return "", err
	}
	plain, err := s.Sealer.Open(sealed.Ciphertext, sealed.KeyVersion, sessionAD(session))
	if err != nil {
		return "", ErrCredential
	}
	var pages []plugin.PageCredential
	if json.Unmarshal(plain, &pages) != nil {
		return "", ErrCredential
	}
	for _, p := range pages {
		if p.ID == account && p.Token != "" {
			return p.Token, nil
		}
	}
	return "", ErrCredential
}

// Upsert applies a versioned connection change. Provider calls happen before or after, never inside, a DB transaction.
func (s *ChannelService) Upsert(ctx context.Context, c Connection) (UpsertResult, error) {
	d, known := s.Platforms.Describe(c.Platform)
	if !known {
		return UpsertResult{}, ErrUnavailable
	}
	switch d.Auth {
	case plugin.AuthStaticToken:
		return s.upsertTokenBot(ctx, c)
	case plugin.AuthURLToken:
		return s.upsertURLBot(ctx, c)
	case plugin.AuthOAuthCode:
		return s.upsertOAuth(ctx, c)
	}
	return UpsertResult{}, ErrUnavailable
}

func (s *ChannelService) upsertOAuth(ctx context.Context, c Connection) (UpsertResult, error) {
	provider, err := s.Platforms.Provisioner(c.Platform)
	if err != nil {
		return UpsertResult{}, ErrUnavailable
	}
	change := CredentialChange{}
	subscribed := false
	newToken := ""
	if c.OAuthSessionID != "" {
		token, err := s.sessionToken(ctx, c.Platform, c.OAuthSessionID, c.AccountID)
		if err != nil {
			return UpsertResult{}, err
		}
		if c.Enabled {
			if err := provider.Subscribe(ctx, c.AccountID, token); err != nil {
				return UpsertResult{}, ErrProvider
			}
			subscribed = true
		}
		sealed, err := s.Sealer.Seal([]byte(token), connectionAD(c.ID))
		if err != nil {
			return UpsertResult{}, ErrCredential
		}
		change.Set = &Sealed{sealed, s.KeyVer}
		newToken = token
	} else if !c.Enabled && c.UnsubscribeOnDisable {
		change.Wipe = true
		if _, current, err := s.Store.ConnectionCredential(ctx, c.ID); err == nil && current != nil {
			// Best effort: a revoked token cannot unsubscribe, and the disabled binding quarantines webhooks anyway.
			if token, err := s.Sealer.Open(current.Ciphertext, current.KeyVersion, connectionAD(c.ID)); err == nil {
				subscribed = provider.Unsubscribe(ctx, c.AccountID, string(token)) != nil
			}
		}
	} else if c.Enabled {
		if _, current, err := s.Store.ConnectionCredential(ctx, c.ID); err == nil {
			subscribed = current != nil
		}
	}
	if err := s.Store.PutConnection(ctx, c, change); err != nil {
		return UpsertResult{}, err
	}
	return UpsertResult{ID: c.ID, Version: c.Version, Enabled: c.Enabled, Subscribed: subscribed, Scopes: s.inspect(ctx, c, newToken)}, nil
}

// inspect reads and records a new token's permissions. It is best effort: failing to read them must not fail a
// connection that already works for messaging.
func (s *ChannelService) inspect(ctx context.Context, c Connection, token string) []string {
	inspector, err := s.Platforms.Inspector(c.Platform)
	if err != nil || token == "" {
		return nil
	}
	scopes, err := inspector.Permissions(ctx, c.AccountID, token)
	if err != nil || s.Store.SaveGrantScopes(ctx, c.ID, scopes) != nil {
		return nil
	}
	return scopes
}

// tokenBots and urlBots return a platform's bot provisioner when it is enabled and webhooks can be registered.
func (s *ChannelService) tokenBots(platform string) (plugin.BotProvisioner, error) {
	bots, err := s.Platforms.TokenBots(platform)
	if err != nil || s.WebhookBase == "" {
		return nil, ErrUnavailable
	}
	return bots, nil
}

func (s *ChannelService) urlBots(platform string) (plugin.URLBotProvisioner, error) {
	bots, err := s.Platforms.URLBots(platform)
	if err != nil || s.WebhookBase == "" {
		return nil, ErrUnavailable
	}
	return bots, nil
}

// VerifyBot checks a bot token with the provider and returns only the bot identity; the token is not stored.
func (s *ChannelService) VerifyBot(ctx context.Context, platform, token string) (plugin.BotIdentity, error) {
	bots, err := s.tokenBots(platform)
	if err != nil {
		return plugin.BotIdentity{}, err
	}
	bot, err := bots.GetMe(ctx, token)
	if errors.Is(err, plugin.ErrInvalidCredential) {
		return plugin.BotIdentity{}, ErrCredential
	}
	if err != nil {
		return plugin.BotIdentity{}, ErrProvider
	}
	return bot, nil
}

// WebhookSecret returns a connection with its decrypted webhook secret for inbound verification.
func (s *ChannelService) WebhookSecret(ctx context.Context, id string) (Connection, []byte, error) {
	c, sealed, err := s.Store.ConnectionSecret(ctx, id)
	if err != nil {
		return c, nil, err
	}
	if sealed == nil {
		return c, nil, ErrCredential
	}
	secret, err := s.Sealer.Open(sealed.Ciphertext, sealed.KeyVersion, webhookAD(id))
	if err != nil {
		return c, nil, ErrCredential
	}
	return c, secret, nil
}

// storedBot decrypts the stored token and webhook secret; empty values mean none are usable.
func (s *ChannelService) storedBot(ctx context.Context, id string) (string, string) {
	_, token, err := s.Store.ConnectionCredential(ctx, id)
	if err != nil || token == nil {
		return "", ""
	}
	plainToken, err := s.Sealer.Open(token.Ciphertext, token.KeyVersion, connectionAD(id))
	if err != nil {
		return "", ""
	}
	_, secret, err := s.WebhookSecret(ctx, id)
	if err != nil {
		return string(plainToken), ""
	}
	return string(plainToken), string(secret)
}

// callback is a bot connection's webhook URL: <WebhookBase>/webhooks/<platform>/<connection id>.
func (s *ChannelService) callback(c Connection) string {
	return strings.TrimRight(s.WebhookBase, "/") + "/webhooks/" + c.Platform + "/" + c.ID
}

// upsertTokenBot applies a change to a pasted-token bot. A new token is verified against the bound bot ID first.
func (s *ChannelService) upsertTokenBot(ctx context.Context, c Connection) (UpsertResult, error) {
	bots, err := s.tokenBots(c.Platform)
	if err != nil {
		return UpsertResult{}, err
	}
	if c.BotToken != "" {
		bot, err := s.VerifyBot(ctx, c.Platform, c.BotToken)
		if err != nil {
			return UpsertResult{}, err
		}
		if bot.ID != c.AccountID {
			return UpsertResult{}, ErrConflict
		}
	}
	return s.upsertBot(ctx, c, bots, c.BotToken)
}

// VerifyURLBot generates a bot token for the platform at rawURL (for botID, or a new bot ID when empty), checks with
// getMe that the platform answers as that bot, and stages the URL and token sealed for OAuthSessionTTL. Only
// identities are returned; PUT /internal/connections with the session ID binds the credential to a connection.
func (s *ChannelService) VerifyURLBot(ctx context.Context, platform, rawURL, botID string) (TestPlatformSession, error) {
	bots, err := s.urlBots(platform)
	if err != nil {
		return TestPlatformSession{}, err
	}
	credential, id, err := bots.NewCredential(ctx, rawURL, botID)
	if errors.Is(err, plugin.ErrInvalidCredential) {
		return TestPlatformSession{}, ErrCredential
	}
	if err != nil {
		return TestPlatformSession{}, err
	}
	bot, err := bots.GetMe(ctx, credential)
	if errors.Is(err, plugin.ErrInvalidCredential) {
		return TestPlatformSession{}, ErrCredential
	}
	if err != nil {
		return TestPlatformSession{}, ErrProvider
	}
	if bot.ID != id {
		return TestPlatformSession{}, ErrCredential
	}
	plain, err := json.Marshal(stagedBot{BotID: id, Credential: credential})
	if err != nil {
		return TestPlatformSession{}, ErrCredential
	}
	session := uuid.NewString()
	sealed, err := s.Sealer.Seal(plain, sessionAD(session))
	if err != nil {
		return TestPlatformSession{}, ErrCredential
	}
	now := s.now()
	result := TestPlatformSession{OAuthSessionID: session, ExpiresAt: now.Add(OAuthSessionTTL), BotID: id, DisplayName: bot.DisplayName, Username: bot.Username}
	if err := s.Store.SaveOAuthSession(ctx, session, platform, Sealed{sealed, s.KeyVer}, result.ExpiresAt, now); err != nil {
		return TestPlatformSession{}, err
	}
	return result, nil
}

// upsertURLBot applies a URL bot change. A staged session (connect or URL change) must be for the connection's bot;
// its credential replaces the stored one with a fresh webhook secret. With the platform disabled, pause and disconnect
// still apply (disconnect wipes the URL, token and secret) without calling it; everything else is refused.
func (s *ChannelService) upsertURLBot(ctx context.Context, c Connection) (UpsertResult, error) {
	bots, err := s.urlBots(c.Platform)
	if err != nil {
		if c.Enabled || c.OAuthSessionID != "" {
			return UpsertResult{}, err
		}
		if err := s.Store.PutConnection(ctx, c, CredentialChange{Wipe: c.UnsubscribeOnDisable}); err != nil {
			return UpsertResult{}, err
		}
		return UpsertResult{ID: c.ID, Version: c.Version, Enabled: false}, nil
	}
	credential := ""
	if c.OAuthSessionID != "" {
		sealed, err := s.Store.OAuthSession(ctx, c.OAuthSessionID, c.Platform, s.now())
		if err != nil {
			return UpsertResult{}, err
		}
		plain, err := s.Sealer.Open(sealed.Ciphertext, sealed.KeyVersion, sessionAD(c.OAuthSessionID))
		if err != nil {
			return UpsertResult{}, ErrCredential
		}
		var staged stagedBot
		if json.Unmarshal(plain, &staged) != nil || staged.Credential == "" {
			return UpsertResult{}, ErrCredential
		}
		if staged.BotID != c.AccountID {
			return UpsertResult{}, ErrConflict
		}
		credential = staged.Credential
	}
	return s.upsertBot(ctx, c, bots, credential)
}

// upsertBot applies a bot connection change (Telegram, test platform). A new credential (already verified for the
// bound bot) is sealed with a fresh webhook secret; both are persisted before setWebhook so the first callback is
// verifiable. Pause/disconnect delete the webhook; disconnect also wipes the credential and secret.
func (s *ChannelService) upsertBot(ctx context.Context, c Connection, bots plugin.BotProvisioner, token string) (UpsertResult, error) {
	change := CredentialChange{Wipe: !c.Enabled && c.UnsubscribeOnDisable}
	secret := ""
	if token != "" {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return UpsertResult{}, ErrCredential
		}
		secret = base64.RawURLEncoding.EncodeToString(raw)
		sealedToken, err := s.Sealer.Seal([]byte(token), connectionAD(c.ID))
		if err != nil {
			return UpsertResult{}, ErrCredential
		}
		sealedSecret, err := s.Sealer.Seal([]byte(secret), webhookAD(c.ID))
		if err != nil {
			return UpsertResult{}, ErrCredential
		}
		change.Set, change.WebhookSecret = &Sealed{sealedToken, s.KeyVer}, sealedSecret
	} else {
		token, secret = s.storedBot(ctx, c.ID)
	}
	if c.Enabled && (token == "" || secret == "") {
		return UpsertResult{}, ErrCredential
	}
	if err := s.Store.PutConnection(ctx, c, change); err != nil {
		return UpsertResult{}, err
	}
	subscribed := false
	switch {
	case c.Enabled:
		if err := bots.SetWebhook(ctx, token, s.callback(c), secret); err != nil {
			return UpsertResult{}, ErrProvider
		}
		subscribed = true
	case token != "":
		// Best effort: a revoked token cannot delete its webhook, and a disabled connection quarantines updates anyway.
		subscribed = bots.DeleteWebhook(ctx, token) != nil
	}
	return UpsertResult{ID: c.ID, Version: c.Version, Enabled: c.Enabled, Subscribed: subscribed}, nil
}

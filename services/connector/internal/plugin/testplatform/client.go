package testplatform

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/telegram"
)

// credential is what the connector stores, sealed, for one connection: the platform origin and the bot token the
// connector generated. Both are secret: the tunnel URL reaches the owner's machine and the token authenticates the bot.
type credential struct {
	BaseURL string `json:"base_url"`
	Token   string `json:"token"`
}

// Bot IDs are random in [minBotID, maxBotID): at least 10 digits and below 2^53, so a browser reads them exactly.
var (
	minBotID = big.NewInt(1_000_000_000)
	maxBotID = big.NewInt(9_000_000_000_000_000)
)

func newBotID() (string, error) {
	n, err := rand.Int(rand.Reader, new(big.Int).Sub(maxBotID, minBotID))
	if err != nil {
		return "", err
	}
	return n.Add(n, minBotID).String(), nil
}

// newToken returns a Bot API token for a bot: its ID, a colon and 40 random URL-safe characters.
func newToken(botID string) (string, error) {
	raw := make([]byte, 30)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return botID + ":" + base64.RawURLEncoding.EncodeToString(raw), nil
}

// Client calls each connection's own test platform with the Telegram Bot API wire format, through the guarded HTTP
// client. The "token" argument of its plugin methods is the opaque connection credential from NewCredential, never
// a bare token. Errors are sanitized: no URL, token or provider body.
type Client struct {
	Guard Guard
	HTTP  *http.Client
}

// NewClient returns a client for a guard.
func NewClient(g Guard) *Client { return &Client{Guard: g, HTTP: g.HTTPClient()} }

// NewCredential checks a platform URL (refusing blocked addresses) and returns a fresh credential for botID, or for
// a new random bot ID when botID is empty, with the bot ID. A refused URL returns plugin.ErrInvalidCredential.
func (c *Client) NewCredential(ctx context.Context, rawURL, botID string) (string, string, error) {
	origin, err := c.Guard.Check(ctx, rawURL)
	if err != nil {
		return "", "", plugin.ErrInvalidCredential
	}
	if botID == "" {
		if botID, err = newBotID(); err != nil {
			return "", "", errors.New("bot id unavailable")
		}
	} else if !telegram.ValidBotID(botID) {
		return "", "", plugin.ErrInvalidCredential
	}
	token, err := newToken(botID)
	if err != nil {
		return "", "", errors.New("token unavailable")
	}
	raw, err := json.Marshal(credential{BaseURL: origin, Token: token})
	if err != nil {
		return "", "", errors.New("credential unavailable")
	}
	return string(raw), botID, nil
}

// api opens a credential. The stored URL is normalized again, so a URL the current guard refuses (for example a
// loopback URL after TEST_PLATFORM_ALLOW_LOOPBACK was turned off) is never called.
func (c *Client) api(value string) (*telegram.BotAPI, string, bool) {
	var cred credential
	if json.Unmarshal([]byte(value), &cred) != nil || !telegram.ValidToken(cred.Token) {
		return nil, "", false
	}
	origin, err := c.Guard.Normalize(cred.BaseURL)
	if err != nil {
		return nil, "", false
	}
	return &telegram.BotAPI{BaseURL: origin, Client: c.HTTP}, cred.Token, true
}

// GetMe verifies the platform answers as the credential's bot. A refused credential returns
// plugin.ErrInvalidCredential.
func (c *Client) GetMe(ctx context.Context, value string) (plugin.BotIdentity, error) {
	api, token, ok := c.api(value)
	if !ok {
		return plugin.BotIdentity{}, plugin.ErrInvalidCredential
	}
	return api.GetMe(ctx, token)
}

// SetWebhook registers the connection's callback and secret_token on the platform.
func (c *Client) SetWebhook(ctx context.Context, value, callback, secret string) error {
	api, token, ok := c.api(value)
	if !ok {
		return plugin.ErrInvalidCredential
	}
	return api.SetWebhook(ctx, token, callback, secret)
}

// DeleteWebhook stops delivery to the connector.
func (c *Client) DeleteWebhook(ctx context.Context, value string) error {
	api, token, ok := c.api(value)
	if !ok {
		return plugin.ErrInvalidCredential
	}
	return api.DeleteWebhook(ctx, token)
}

// refused is the definitive failure of a send whose credential cannot be used: no request was made.
func refused() error {
	return &plugin.ProviderError{Category: delivery.ErrorAuthExpired, Code: "url_refused"}
}

// SendText performs one sendMessage call; callers must never retry an Unknown failure.
func (c *Client) SendText(ctx context.Context, account, value, chat, text string) (string, error) {
	api, token, ok := c.api(value)
	if !ok {
		return "", refused()
	}
	return api.SendText(ctx, account, token, chat, text)
}

// SendMedia performs one sendPhoto, sendVideo or sendDocument call with a URL the platform fetches.
func (c *Client) SendMedia(ctx context.Context, account, value, chat string, m plugin.OutboundMedia) (string, error) {
	api, token, ok := c.api(value)
	if !ok {
		return "", refused()
	}
	return api.SendMedia(ctx, account, token, chat, m)
}

var _ plugin.BotProvisioner = (*Client)(nil)
var _ plugin.TextSender = (*Client)(nil)
var _ plugin.MediaSender = (*Client)(nil)

// Package testplatform is the "Test platform" channel: a bot platform at a tenant-supplied URL that speaks the
// Telegram Bot API wire format (the local mock platform exposed through a tunnel). The connector generates each
// connection's bot token itself and calls only the connection's own URL, through a client that refuses private,
// loopback, link-local, CGNAT and metadata addresses at dial time. The type is off unless TEST_PLATFORM_ENABLED is
// set. Tokens, webhook secrets, platform URLs and message text never appear in returned errors, events or logs.
package testplatform

import (
	"crypto/subtle"
	"errors"
	"net/url"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/telegram"
)

// AppID is the connector app identity shared by all test platform connections; it equals the platform name.
const AppID = events.PlatformTestPlatform

// SecretHeader carries the per-connection secret_token registered through setWebhook (the Bot API header).
const SecretHeader = telegram.SecretHeader

// Plugin verifies and parses test platform webhooks (Telegram Update format) and calls platforms through the
// embedded client. Disabled keeps existing connections removable while the platform is switched off.
type Plugin struct {
	*Client
	Disabled bool
}

func (p Plugin) Describe() plugin.Descriptor {
	return plugin.Descriptor{Platform: AppID, ChannelKinds: []string{"bot"}, Auth: plugin.AuthURLToken, Webhook: plugin.WebhookPerChannel,
		Messaging: &plugin.MessagingSpec{MediaKinds: []string{"image", "video", "file"}}, Disabled: p.Disabled}
}

// ValidConnection: the credential arrives only as a staged session from the verify endpoint, to enable the connection.
func (Plugin) ValidConnection(c plugin.ConnectionConfig) bool {
	if c.AppID != AppID || c.BotToken != "" || c.CredentialRef != "" || !telegram.ValidBotID(c.AccountID) {
		return false
	}
	return c.OAuthSessionID == "" || (c.Enabled && !c.UnsubscribeOnDisable)
}

// ValidInput bounds the platform URL; bot_id (optional) keeps an existing bot when its connection changes URL.
func (Plugin) ValidInput(rawURL, botID string) bool {
	return rawURL != "" && len(rawURL) <= MaxURLBytes && (botID == "" || telegram.ValidBotID(botID))
}

func (Plugin) SignatureHeader() string { return SecretHeader }

// Verify compares the secret header with the connection's webhook secret in constant time.
func (Plugin) Verify(_ []byte, header string, secret []byte) error {
	if len(secret) == 0 || subtle.ConstantTimeCompare([]byte(header), secret) != 1 {
		return errors.New("invalid secret token")
	}
	return nil
}

func (Plugin) Challenge(url.Values, string) (string, error) { return "", plugin.ErrUnsupported }

// Parse normalizes one Update exactly as Telegram does (private-chat messages only; other updates are dropped), then
// marks the events as test platform events. Attachments stay placeholders: their file ids belong to the test
// platform, so no media is registered from them.
func (Plugin) Parse(body []byte, received time.Time) ([]plugin.Item, error) {
	items, err := telegram.TelegramPlugin{}.Parse(body, received)
	for i := range items {
		items[i].Event.Platform = AppID
		items[i].Media = nil
	}
	return items, err
}

var _ plugin.Plugin = Plugin{}
var _ plugin.Webhook = Plugin{}

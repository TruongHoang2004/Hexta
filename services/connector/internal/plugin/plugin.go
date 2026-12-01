package plugin

import (
	"context"
	"errors"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"net/url"
	"time"
)

var ErrUnsupported = errors.New("unsupported capability")

type Capabilities struct{ Webhook, Fetch, Settings, Outbound bool }
type Item struct {
	AccountID string
	Event     messaging.MessageReceived
	Reason    string
	// Media holds the provider references of the item's attachments, aligned with Event.UnsupportedMedia. They are
	// plaintext secrets-in-transit (signed CDN URLs, file ids): the inbound service seals them into SealedMedia and
	// clears this field before storage; they are never logged.
	Media []RemoteMedia
	// SealedMedia is Media sealed for the outbox; nil when there is nothing to register or sealing is disabled.
	SealedMedia *SealedMedia
}

// MaxTelegramFileBytes is the Bot API getFile download limit; larger files are left as placeholders.
const MaxTelegramFileBytes = 20 << 20

// RemoteMedia is one attachment the media service can fetch. Index is its position in Event.UnsupportedMedia; Kind
// is a stored media kind (image, video or file). Facebook gives a signed CDN URL; Telegram gives a file id that the
// relay resolves with getFile. URL, FileID and Filename are customer data: never log them.
type RemoteMedia struct {
	Index    int    `json:"index"`
	Kind     string `json:"kind"`
	URL      string `json:"url,omitempty"`
	FileID   string `json:"file_id,omitempty"`
	FileSize int64  `json:"file_size,omitempty"`
	Filename string `json:"filename,omitempty"`
}

// SealedMedia is the JSON of an item's []RemoteMedia sealed with the connector credential key.
type SealedMedia struct {
	Ciphertext []byte
	KeyVersion int
}
type Webhook interface {
	Verify([]byte, string, []byte) error
	Challenge(url.Values, string) (string, error)
	Parse([]byte, time.Time) ([]Item, error)
}
type FetchRequest struct {
	AccountID, Cursor, Mode string
	Limit                   int
}
type Page struct {
	Items      []Item
	NextCursor string
	RetryAfter time.Duration
}
type Fetcher interface {
	Fetch(context.Context, FetchRequest) (Page, error)
}
type Settings interface {
	Subscribe(context.Context, string) error
}

// Outbound requires a current, single-attempt API permit. The generic Sender capability stays unwired;
// Facebook text delivery uses TextSender through the durable outbound attempt flow.
type SendRequest struct{ IntentID, AttemptID, Permit, Text string }
type Sender interface {
	Send(context.Context, SendRequest) error
}

// PageCredential is a provider account and its access token, held only in memory or sealed at rest.
type PageCredential struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Token string `json:"access_token"`
}

// Provisioner exchanges owner consent and manages the provider webhook subscription.
type Provisioner interface {
	ExchangeCode(ctx context.Context, code, redirectURI string) ([]PageCredential, error)
	Subscribe(ctx context.Context, accountID, token string) error
	Unsubscribe(ctx context.Context, accountID, token string) error
}

// BotIdentity is a provider bot account verified with its own token.
type BotIdentity struct{ ID, DisplayName, Username string }

// ErrInvalidCredential means the provider rejected a credential or it is malformed.
var ErrInvalidCredential = errors.New("invalid credential")

// BotProvisioner verifies bot tokens and manages a per-connection, secret-authenticated webhook (Telegram).
type BotProvisioner interface {
	GetMe(ctx context.Context, token string) (BotIdentity, error)
	SetWebhook(ctx context.Context, token, callback, secret string) error
	DeleteWebhook(ctx context.Context, token string) error
}

// TextSender performs exactly one provider call; callers must not retry an Unknown ProviderError.
type TextSender interface {
	SendText(ctx context.Context, accountID, token, recipient, text string) (string, error)
}

// Outbound media categories (SendCompleted error categories in the shared delivery contract). Both are definitive
// failures, never Unknown.
const (
	// ErrorMediaUnavailable: the attachment could not be resolved to a URL (not ready, not found, wrong kind, media
	// disabled or unreachable), so no provider call was made.
	ErrorMediaUnavailable = delivery.ErrorMediaUnavailable
	// ErrorMediaRejected: the provider refused the attachment URL or its content (fetch failed, wrong type, too big).
	ErrorMediaRejected = delivery.ErrorMediaRejected
)

// OutboundMedia is one attachment sent by URL. Kind is image, video or file. URL is a presigned GET (a bearer link)
// and Filename is customer data: never log either or put them in an error. Providers that fetch by URL cannot set a
// file name, so Filename is informational.
type OutboundMedia struct {
	Kind, URL, Filename string
}

// MediaSender performs exactly one provider call that sends one attachment by URL; callers must not retry an Unknown
// ProviderError.
type MediaSender interface {
	SendMedia(ctx context.Context, accountID, token, recipient string, m OutboundMedia) (string, error)
}

// Profile is a customer's provider profile. Name is sanitized and may be empty; PictureURL is a signed, expiring CDN
// URL and may be empty. Both are customer data and must never be logged.
type Profile struct {
	Name       string
	PictureURL string
}

// ProfileLookup reads a customer's profile with an account token (Facebook: PSID → name and picture).
type ProfileLookup interface {
	SenderProfile(ctx context.Context, token, userID string) (Profile, error)
}

// BotFile is a Telegram file resolved by getFile: its download path and size (0 when unknown).
type BotFile struct {
	Path string
	Size int64
}

// PhotoSize is one size of a Telegram photo.
type PhotoSize struct {
	FileID        string
	Width, Height int
	FileSize      int64
}

// BotFiles resolves Telegram files with a bot token. FileURL contains the token: pass it only to the media service,
// never store or log it.
type BotFiles interface {
	GetFile(ctx context.Context, token, fileID string) (BotFile, error)
	// GetUserProfilePhotos returns the sizes of the user's current profile photo; nil when the user has none.
	GetUserProfilePhotos(ctx context.Context, token, userID string) ([]PhotoSize, error)
	FileURL(token, path string) string
}

// ProviderError is a sanitized provider failure. Unknown means the request may have reached the provider.
type ProviderError struct {
	Category string
	Code     string
	Unknown  bool
	// Status is the provider's HTTP status for an error response; 0 when no response was read.
	Status int
}

func (e *ProviderError) Error() string { return "provider request failed: " + e.Category }

type Plugin interface {
	Platform() string
	Capabilities() Capabilities
}
type BasePlugin struct{}

func (BasePlugin) Platform() string                                  { return "base" }
func (BasePlugin) Capabilities() Capabilities                        { return Capabilities{} }
func (BasePlugin) Verify([]byte, string, []byte) error               { return ErrUnsupported }
func (BasePlugin) Challenge(url.Values, string) (string, error)      { return "", ErrUnsupported }
func (BasePlugin) Parse([]byte, time.Time) ([]Item, error)           { return nil, ErrUnsupported }
func (BasePlugin) Fetch(context.Context, FetchRequest) (Page, error) { return Page{}, ErrUnsupported }
func (BasePlugin) Subscribe(context.Context, string) error           { return ErrUnsupported }
func (BasePlugin) Send(context.Context, SendRequest) error           { return ErrUnsupported }

type Registry struct{ plugins map[string]Plugin }

func NewRegistry(ps ...Plugin) (*Registry, error) {
	r := &Registry{map[string]Plugin{}}
	for _, p := range ps {
		if p == nil || p.Platform() == "" || r.plugins[p.Platform()] != nil {
			return nil, errors.New("invalid plugin registration")
		}
		c := p.Capabilities()
		if c.Webhook {
			if _, ok := p.(Webhook); !ok {
				return nil, ErrUnsupported
			}
		}
		if c.Fetch {
			if _, ok := p.(Fetcher); !ok {
				return nil, ErrUnsupported
			}
		}
		if c.Settings {
			if _, ok := p.(Settings); !ok {
				return nil, ErrUnsupported
			}
		}
		if c.Outbound {
			if _, ok := p.(Sender); !ok {
				return nil, ErrUnsupported
			}
		}
		r.plugins[p.Platform()] = p
	}
	return r, nil
}
func (r *Registry) Webhook(platform string) (Webhook, error) {
	p := r.plugins[platform]
	if p == nil || !p.Capabilities().Webhook {
		return nil, ErrUnsupported
	}
	return p.(Webhook), nil
}

var _ Webhook = BasePlugin{}
var _ Fetcher = BasePlugin{}
var _ Settings = BasePlugin{}
var _ Sender = BasePlugin{}

func (r *Registry) Fetcher(platform string) (Fetcher, error) {
	p := r.plugins[platform]
	if p == nil || !p.Capabilities().Fetch {
		return nil, ErrUnsupported
	}
	return p.(Fetcher), nil
}

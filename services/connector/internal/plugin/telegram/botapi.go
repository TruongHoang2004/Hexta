package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"

	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

// tokenPattern is the BotFather token shape: numeric bot ID, colon, secret.
var tokenPattern = regexp.MustCompile(`^[0-9]{1,20}:[A-Za-z0-9_-]{30,80}$`)

var botIDPattern = regexp.MustCompile(`^[0-9]{1,20}$`)

// ValidBotID reports whether an account ID is a numeric Telegram bot ID.
func ValidBotID(id string) bool { return botIDPattern.MatchString(id) }

// ErrInvalidToken means the token is malformed or Telegram rejected it (401/404).
var ErrInvalidToken = plugin.ErrInvalidCredential

// ValidToken reports whether a token has the BotFather shape. It does not prove the token is live.
func ValidToken(token string) bool { return tokenPattern.MatchString(token) }

// TokenBotID returns the bot ID embedded in a well-formed token.
func TokenBotID(token string) string {
	id, _, _ := strings.Cut(token, ":")
	return id
}

// BotAPI calls the Telegram Bot API. The token is part of the request path, so neither URLs nor transport errors
// are ever returned or logged: every failure is a sanitized ProviderError or ErrInvalidToken.
type BotAPI struct {
	BaseURL string
	Client  *http.Client
}

func NewBotAPI(baseURL string) *BotAPI {
	if baseURL == "" {
		baseURL = "https://api.telegram.org"
	}
	return &BotAPI{BaseURL: strings.TrimRight(baseURL, "/"), Client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Classify maps Bot API failures to outbound categories. Telegram reports errors as an HTTP status plus a description.
func Classify(status int, description string) *plugin.ProviderError {
	code := strconv.Itoa(status)
	d := strings.ToLower(description)
	switch {
	case status == http.StatusUnauthorized || status == http.StatusNotFound:
		return &plugin.ProviderError{Category: delivery.ErrorAuthExpired, Code: code}
	case status == http.StatusForbidden:
		// "bot was blocked by the user", "user is deactivated", "bot can't initiate conversation with a user".
		return &plugin.ProviderError{Category: delivery.ErrorBotBlocked, Code: code}
	case status == http.StatusBadRequest && strings.Contains(d, "chat not found"):
		return &plugin.ProviderError{Category: delivery.ErrorChatNotFound, Code: code}
	case status == http.StatusTooManyRequests:
		return &plugin.ProviderError{Category: delivery.ErrorRateLimit, Code: code}
	case status >= 500:
		return &plugin.ProviderError{Category: delivery.ErrorTransport, Code: code, Unknown: true}
	}
	return &plugin.ProviderError{Category: delivery.ErrorTransport, Code: code}
}

// mediaRejections are stable, lower-case substrings of Bot API 400 descriptions for a URL or file Telegram refused.
var mediaRejections = []string{
	"wrong file identifier/http url specified",
	"failed to get http url content",
	"wrong type of the web page content",
	"file is too big",
}

// ClassifyMedia is Classify for sendPhoto/sendVideo/sendDocument: a 400 about the URL or its content is the definitive
// media_rejected category.
func ClassifyMedia(status int, description string) *plugin.ProviderError {
	if status == http.StatusBadRequest {
		d := strings.ToLower(description)
		for _, s := range mediaRejections {
			if strings.Contains(d, s) {
				return &plugin.ProviderError{Category: plugin.ErrorMediaRejected, Code: strconv.Itoa(status)}
			}
		}
	}
	return Classify(status, description)
}

func (b *BotAPI) call(ctx context.Context, token, method string, input, output any) error {
	return b.callWith(ctx, token, method, input, output, Classify)
}

func (b *BotAPI) callWith(ctx context.Context, token, method string, input, output any, classify func(int, string) *plugin.ProviderError) error {
	if !ValidToken(token) {
		return ErrInvalidToken
	}
	body, err := json.Marshal(input)
	if err != nil {
		return errors.New("invalid bot api request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.BaseURL+"/bot"+token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid bot api request")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := b.Client.Do(req)
	if err != nil {
		// Connection/timeout failures after dispatch cannot prove Telegram did nothing.
		return &plugin.ProviderError{Category: delivery.ErrorTransport, Code: "network", Unknown: true}
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return &plugin.ProviderError{Category: delivery.ErrorTransport, Code: "read", Unknown: true}
	}
	var envelope struct {
		OK          bool            `json:"ok"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
	}
	_ = json.Unmarshal(data, &envelope)
	if res.StatusCode != http.StatusOK || !envelope.OK {
		if res.StatusCode == http.StatusOK {
			return &plugin.ProviderError{Category: delivery.ErrorTransport, Code: "decode", Unknown: true}
		}
		return classify(res.StatusCode, envelope.Description)
	}
	if output != nil && json.Unmarshal(envelope.Result, output) != nil {
		return &plugin.ProviderError{Category: delivery.ErrorTransport, Code: "decode", Unknown: true}
	}
	return nil
}

// GetMe verifies a token and returns the bot identity. A rejected token returns ErrInvalidToken.
func (b *BotAPI) GetMe(ctx context.Context, token string) (plugin.BotIdentity, error) {
	var me struct {
		ID        int64  `json:"id"`
		IsBot     bool   `json:"is_bot"`
		FirstName string `json:"first_name"`
		Username  string `json:"username"`
	}
	err := b.call(ctx, token, "getMe", struct{}{}, &me)
	var pe *plugin.ProviderError
	if errors.As(err, &pe) && pe.Category == delivery.ErrorAuthExpired {
		return plugin.BotIdentity{}, ErrInvalidToken
	}
	if err != nil {
		return plugin.BotIdentity{}, err
	}
	id := strconv.FormatInt(me.ID, 10)
	if !me.IsBot || id != TokenBotID(token) {
		return plugin.BotIdentity{}, ErrInvalidToken
	}
	name := me.FirstName
	if len([]rune(name)) > 200 {
		name = string([]rune(name)[:200])
	}
	if len(me.Username) > 64 {
		me.Username = me.Username[:64]
	}
	return plugin.BotIdentity{ID: id, DisplayName: name, Username: me.Username}, nil
}

// SetWebhook registers the per-connection HTTPS callback with its secret_token, for private message updates only.
func (b *BotAPI) SetWebhook(ctx context.Context, token, callback, secret string) error {
	return b.call(ctx, token, "setWebhook", map[string]any{"url": callback, "secret_token": secret, "allowed_updates": []string{"message"}}, nil)
}

// DeleteWebhook stops delivery and drops updates queued while the bot is paused or disconnected.
func (b *BotAPI) DeleteWebhook(ctx context.Context, token string) error {
	return b.call(ctx, token, "deleteWebhook", map[string]any{"drop_pending_updates": true}, nil)
}

// SendText performs one sendMessage call; callers must never retry an Unknown failure.
func (b *BotAPI) SendText(ctx context.Context, _, token, chat, text string) (string, error) {
	var sent struct {
		MessageID int64 `json:"message_id"`
	}
	if err := b.call(ctx, token, "sendMessage", map[string]string{"chat_id": chat, "text": text}, &sent); err != nil {
		if errors.Is(err, ErrInvalidToken) {
			return "", &plugin.ProviderError{Category: delivery.ErrorAuthExpired, Code: "invalid_token"}
		}
		return "", err
	}
	return strconv.FormatInt(sent.MessageID, 10), nil
}

// botMediaMethods maps an outbound media kind to its Bot API method and the parameter that carries the URL.
var botMediaMethods = map[string][2]string{"image": {"sendPhoto", "photo"}, "video": {"sendVideo", "video"}, "file": {"sendDocument", "document"}}

// SendMedia performs one sendPhoto, sendVideo or sendDocument call that Telegram fetches from m.URL (photos up to
// 5 MB, other files up to 20 MB); callers must never retry an Unknown failure. Errors never include the URL.
func (b *BotAPI) SendMedia(ctx context.Context, _, token, chat string, m plugin.OutboundMedia) (string, error) {
	method, ok := botMediaMethods[m.Kind]
	if !ok || m.URL == "" {
		// No request was made, so the failure is definitive.
		return "", &plugin.ProviderError{Category: plugin.ErrorMediaUnavailable, Code: "invalid_media"}
	}
	var sent struct {
		MessageID int64 `json:"message_id"`
	}
	if err := b.callWith(ctx, token, method[0], map[string]string{"chat_id": chat, method[1]: m.URL}, &sent, ClassifyMedia); err != nil {
		if errors.Is(err, ErrInvalidToken) {
			return "", &plugin.ProviderError{Category: delivery.ErrorAuthExpired, Code: "invalid_token"}
		}
		return "", err
	}
	return strconv.FormatInt(sent.MessageID, 10), nil
}

// filePathPattern is the shape of a getFile file_path (for example "photos/file_12.jpg").
var filePathPattern = regexp.MustCompile(`^[A-Za-z0-9_./-]{1,512}$`)

// GetFile resolves a file id to its download path. The path is valid for at least one hour; Telegram serves files up
// to 20 MB. Neither the file id nor the path appears in returned errors.
func (b *BotAPI) GetFile(ctx context.Context, token, fileID string) (plugin.BotFile, error) {
	if fileID == "" {
		return plugin.BotFile{}, errors.New("invalid file request")
	}
	var out struct {
		FileSize int64  `json:"file_size"`
		FilePath string `json:"file_path"`
	}
	if err := b.call(ctx, token, "getFile", map[string]string{"file_id": fileID}, &out); err != nil {
		return plugin.BotFile{}, err
	}
	if !filePathPattern.MatchString(out.FilePath) || strings.Contains(out.FilePath, "..") || strings.HasPrefix(out.FilePath, "/") || out.FileSize < 0 {
		return plugin.BotFile{}, &plugin.ProviderError{Category: delivery.ErrorTransport, Code: "decode"}
	}
	return plugin.BotFile{Path: out.FilePath, Size: out.FileSize}, nil
}

// GetUserProfilePhotos returns the sizes of the user's current profile photo (getUserProfilePhotos, limit 1), or nil
// when the user has none or hides it from the bot.
func (b *BotAPI) GetUserProfilePhotos(ctx context.Context, token, userID string) ([]plugin.PhotoSize, error) {
	id, err := strconv.ParseInt(userID, 10, 64)
	if err != nil || id <= 0 {
		return nil, errors.New("invalid profile request")
	}
	var out struct {
		Photos [][]struct {
			FileID   string `json:"file_id"`
			Width    int    `json:"width"`
			Height   int    `json:"height"`
			FileSize int64  `json:"file_size"`
		} `json:"photos"`
	}
	if err := b.call(ctx, token, "getUserProfilePhotos", map[string]int64{"user_id": id, "limit": 1}, &out); err != nil {
		return nil, err
	}
	if len(out.Photos) == 0 {
		return nil, nil
	}
	sizes := make([]plugin.PhotoSize, 0, len(out.Photos[0]))
	for _, p := range out.Photos[0] {
		if p.FileID != "" && len(p.FileID) <= 512 {
			sizes = append(sizes, plugin.PhotoSize{FileID: p.FileID, Width: p.Width, Height: p.Height, FileSize: p.FileSize})
		}
	}
	return sizes, nil
}

// FileURL is the download URL of a resolved file. It contains the bot token: pass it only to the media service over
// the internal call; never store, log or return it in an error.
func (b *BotAPI) FileURL(token, path string) string {
	return b.BaseURL + "/file/bot" + token + "/" + path
}

var _ plugin.BotFiles = (*BotAPI)(nil)
var _ plugin.TextSender = (*BotAPI)(nil)
var _ plugin.MediaSender = (*BotAPI)(nil)
var _ plugin.BotProvisioner = (*BotAPI)(nil)

package facebook

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

// Graph calls Meta Graph API. Tokens and the app secret travel only in request bodies/headers or the
// documented OAuth exchange query; returned errors never include URLs, bodies or credentials.
type Graph struct {
	BaseURL, Version, AppID string
	AppSecret               []byte
	Client                  *http.Client
	// VideoURL and UploadURL are Meta's separate hosts for video publishing and Reel uploads.
	VideoURL, UploadURL string
}

// videoTimeout bounds a call during which Meta downloads a video.
const videoTimeout = 5 * time.Minute

func NewGraph(baseURL, version, appID string, secret []byte) *Graph {
	// An overridden base (tests, mock platform) serves all three.
	video, upload := baseURL, baseURL
	if baseURL == "" {
		baseURL, video, upload = "https://graph.facebook.com", "https://graph-video.facebook.com", "https://rupload.facebook.com"
	}
	if version == "" {
		version = "v21.0"
	}
	return &Graph{VideoURL: strings.TrimRight(video, "/"), UploadURL: strings.TrimRight(upload, "/"), BaseURL: strings.TrimRight(baseURL, "/"), Version: version, AppID: appID, AppSecret: secret, Client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Classify maps Meta error codes to outbound categories. See Messenger Send API error codes.
func Classify(status, code, subcode int) *plugin.ProviderError {
	c := strconv.Itoa(code)
	if subcode != 0 {
		c += "/" + strconv.Itoa(subcode)
	}
	switch {
	case code == 190 || (code >= 200 && code < 300):
		return &plugin.ProviderError{Category: delivery.ErrorAuthExpired, Code: c}
	case code == 10 || code == 2022 || subcode == 2018278:
		return &plugin.ProviderError{Category: delivery.ErrorWindow24h, Code: c}
	case code == 4 || code == 17 || code == 32 || code == 613 || status == http.StatusTooManyRequests:
		return &plugin.ProviderError{Category: delivery.ErrorRateLimit, Code: c}
	case code == 551 || subcode == 2018001 || subcode == 2018108:
		return &plugin.ProviderError{Category: delivery.ErrorInvalidRecipient, Code: c}
	case status >= 500:
		return &plugin.ProviderError{Category: delivery.ErrorTransport, Code: c, Unknown: true}
	}
	return &plugin.ProviderError{Category: delivery.ErrorTransport, Code: c}
}

func (g *Graph) endpoint(path string) string { return g.BaseURL + "/" + g.Version + "/" + path }

func (g *Graph) do(req *http.Request, out any) error {
	res, err := g.Client.Do(req)
	if err != nil {
		// Connection/timeout failures after dispatch cannot prove the provider did nothing.
		return &plugin.ProviderError{Category: delivery.ErrorTransport, Code: "network", Unknown: true}
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return &plugin.ProviderError{Category: delivery.ErrorTransport, Code: "read", Unknown: true}
	}
	if res.StatusCode != http.StatusOK {
		var body struct {
			Error struct {
				Code    int `json:"code"`
				Subcode int `json:"error_subcode"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &body)
		pe := Classify(res.StatusCode, body.Error.Code, body.Error.Subcode)
		pe.Status = res.StatusCode
		return pe
	}
	if out != nil && json.Unmarshal(data, out) != nil {
		return &plugin.ProviderError{Category: delivery.ErrorTransport, Code: "decode", Unknown: true}
	}
	return nil
}

// ExchangeCode turns an OAuth code into Page credentials. A long-lived user token yields non-expiring Page tokens.
func (g *Graph) ExchangeCode(ctx context.Context, code, redirectURI string) ([]plugin.PageCredential, error) {
	var short struct {
		Token string `json:"access_token"`
	}
	q := url.Values{"client_id": {g.AppID}, "client_secret": {string(g.AppSecret)}, "redirect_uri": {redirectURI}, "code": {code}}
	if err := g.get(ctx, "oauth/access_token?"+q.Encode(), "", &short); err != nil {
		return nil, err
	}
	var long struct {
		Token string `json:"access_token"`
	}
	q = url.Values{"grant_type": {"fb_exchange_token"}, "client_id": {g.AppID}, "client_secret": {string(g.AppSecret)}, "fb_exchange_token": {short.Token}}
	if err := g.get(ctx, "oauth/access_token?"+q.Encode(), "", &long); err != nil || long.Token == "" {
		return nil, errors.New("oauth exchange failed")
	}
	return g.accounts(ctx, long.Token)
}

// maxPages bounds one authorization; the API accepts the same number.
const maxPages = 500

// accounts reads every Page the person manages. Only the cursor is taken from the response, never its next URL.
func (g *Graph) accounts(ctx context.Context, userToken string) ([]plugin.PageCredential, error) {
	result := []plugin.PageCredential{}
	after := ""
	for range maxPages / 100 {
		var pages struct {
			Data   []plugin.PageCredential `json:"data"`
			Paging struct {
				Cursors struct {
					After string `json:"after"`
				} `json:"cursors"`
				Next string `json:"next"`
			} `json:"paging"`
		}
		q := url.Values{"fields": {"id,name,access_token"}, "limit": {"100"}}
		if after != "" {
			q.Set("after", after)
		}
		if err := g.get(ctx, "me/accounts?"+q.Encode(), userToken, &pages); err != nil {
			return nil, err
		}
		for _, p := range pages.Data {
			if p.ID != "" && p.Token != "" && len(p.ID) <= 64 && len(result) < maxPages {
				if len([]rune(p.Name)) > 200 {
					p.Name = string([]rune(p.Name)[:200])
				}
				result = append(result, p)
			}
		}
		after = pages.Paging.Cursors.After
		if pages.Paging.Next == "" || after == "" {
			break
		}
	}
	return result, nil
}

// Permissions asks Meta what a Page token may do. A permission limited to other Pages (granular scopes) is left out.
func (g *Graph) Permissions(ctx context.Context, pageID, token string) ([]string, error) {
	var out struct {
		Data struct {
			Valid    bool     `json:"is_valid"`
			Scopes   []string `json:"scopes"`
			Granular []struct {
				Scope   string   `json:"scope"`
				Targets []string `json:"target_ids"`
			} `json:"granular_scopes"`
		} `json:"data"`
	}
	q := url.Values{"input_token": {token}, "access_token": {g.AppID + "|" + string(g.AppSecret)}}
	if err := g.get(ctx, "debug_token?"+q.Encode(), "", &out); err != nil {
		return nil, err
	}
	if !out.Data.Valid {
		return nil, errors.New("token is not valid")
	}
	elsewhere := map[string]bool{}
	for _, s := range out.Data.Granular {
		if len(s.Targets) > 0 && !slices.Contains(s.Targets, pageID) {
			elsewhere[s.Scope] = true
		}
	}
	result := []string{}
	for _, s := range out.Data.Scopes {
		if !elsewhere[s] {
			result = append(result, s)
		}
	}
	return result, nil
}

func (g *Graph) get(ctx context.Context, path, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.endpoint(path), nil)
	if err != nil {
		return errors.New("invalid graph request")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return g.do(req, out)
}

// Subscribe registers the app's webhook for the Page's message events.
func (g *Graph) Subscribe(ctx context.Context, pageID, token string) error {
	form := url.Values{"subscribed_fields": {"messages,message_echoes"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint(url.PathEscape(pageID)+"/subscribed_apps"), strings.NewReader(form.Encode()))
	if err != nil {
		return errors.New("invalid graph request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Authorization", "Bearer "+token)
	return g.do(req, nil)
}

func (g *Graph) Unsubscribe(ctx context.Context, pageID, token string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, g.endpoint(url.PathEscape(pageID)+"/subscribed_apps"), nil)
	if err != nil {
		return errors.New("invalid graph request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	return g.do(req, nil)
}

// SendText performs one Send API call; callers must never retry an Unknown failure.
func (g *Graph) SendText(ctx context.Context, pageID, token, recipient, text string) (string, error) {
	return g.send(ctx, pageID, token, recipient, map[string]string{"text": text})
}

// graphAttachmentTypes maps an outbound media kind to a Send API attachment type.
var graphAttachmentTypes = map[string]string{"image": "image", "video": "video", "file": "file"}

// SendMedia performs one Send API call with an attachment that Meta fetches from m.URL (not reusable); callers must
// never retry an Unknown failure. Errors never include the URL.
func (g *Graph) SendMedia(ctx context.Context, pageID, token, recipient string, m plugin.OutboundMedia) (string, error) {
	kind := graphAttachmentTypes[m.Kind]
	if kind == "" || m.URL == "" {
		// No request was made, so the failure is definitive.
		return "", &plugin.ProviderError{Category: plugin.ErrorMediaUnavailable, Code: "invalid_media"}
	}
	id, err := g.send(ctx, pageID, token, recipient, map[string]any{"attachment": map[string]any{"type": kind, "payload": map[string]any{"url": m.URL, "is_reusable": false}}})
	return id, classifyMediaError(err)
}

// mediaRejectionCodes are Send API errors for an attachment Meta could not fetch or accept: "(#100) Upload attachment
// failure" (code 100, subcode 2018047) and an attachment that exceeds the size limit (code 100, subcode 2018294).
// They are definitive, so the send is not retried with the same URL.
var mediaRejectionCodes = map[string]bool{"100/2018047": true, "100/2018294": true}

// classifyMediaError turns a provider refusal of the attachment itself into ErrorMediaRejected.
func classifyMediaError(err error) error {
	var pe *plugin.ProviderError
	if errors.As(err, &pe) && mediaRejectionCodes[pe.Code] {
		return &plugin.ProviderError{Category: plugin.ErrorMediaRejected, Code: pe.Code, Status: pe.Status}
	}
	return err
}

func (g *Graph) send(ctx context.Context, pageID, token, recipient string, message any) (string, error) {
	body, _ := json.Marshal(map[string]any{"recipient": map[string]string{"id": recipient}, "messaging_type": "RESPONSE", "message": message})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.endpoint(url.PathEscape(pageID)+"/messages"), bytes.NewReader(body))
	if err != nil {
		return "", errors.New("invalid graph request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	var out struct {
		MessageID string `json:"message_id"`
	}
	if err := g.do(req, &out); err != nil {
		return "", err
	}
	return out.MessageID, nil
}

// SenderProfile reads a Messenger user's display name and profile picture with the Page token in one call:
// GET /{PSID}?fields=first_name,last_name,name,profile_pic (Messenger User Profile API). It prefers Graph's formatted
// name, which keeps the user's own name order (a Vietnamese "Nguyễn Văn A" has first_name "A" and last_name "Nguyễn"),
// and falls back to "first last" only when name is absent. The name is sanitized and may be empty; profile_pic is a
// signed, expiring CDN URL kept only when it is an absolute https URL. The caller bounds the call with its context;
// errors never include the token, the name or the URL.
func (g *Graph) SenderProfile(ctx context.Context, token, psid string) (plugin.Profile, error) {
	if token == "" || psid == "" {
		return plugin.Profile{}, errors.New("invalid profile request")
	}
	var out struct {
		FirstName  string `json:"first_name"`
		LastName   string `json:"last_name"`
		Name       string `json:"name"`
		ProfilePic string `json:"profile_pic"`
	}
	if err := g.get(ctx, url.PathEscape(psid)+"?fields=first_name,last_name,name,profile_pic", token, &out); err != nil {
		return plugin.Profile{}, err
	}
	p := plugin.Profile{Name: messaging.SanitizeSenderName(out.Name)}
	if p.Name == "" {
		p.Name = messaging.SanitizeSenderName(out.FirstName + " " + out.LastName)
	}
	if validRemoteURL(out.ProfilePic) {
		p.PictureURL = out.ProfilePic
	}
	return p, nil
}

var _ plugin.Provisioner = (*Graph)(nil)
var _ plugin.ProfileLookup = (*Graph)(nil)
var _ plugin.TextSender = (*Graph)(nil)
var _ plugin.MediaSender = (*Graph)(nil)

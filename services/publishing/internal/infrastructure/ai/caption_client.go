package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/services/publishing/config"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
)

// CaptionClient asks the AI service for suggested post text. The answer is untrusted candidate data.
type CaptionClient struct {
	endpoint, token string
	client          *http.Client
}

// NewCaptionClient reads the same internal AI HTTP address and token as the other clients. Unconfigured, it fails
// safely when used.
func NewCaptionClient(cfg *config.Config) (*CaptionClient, error) {
	if cfg == nil {
		return nil, errors.New("AI configuration required")
	}
	endpoint := strings.TrimRight(cfg.AI.ConsultURL, "/")
	if endpoint == "" && cfg.AI.InternalToken == "" {
		return &CaptionClient{}, nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.TrimSpace(cfg.AI.InternalToken) == "" {
		return nil, errors.New("invalid internal AI configuration")
	}
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/internal/v1/consult") + "/internal/v1/caption"
	u.RawPath = ""
	return &CaptionClient{endpoint: u.String(), token: cfg.AI.InternalToken, client: &http.Client{Timeout: 60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

// Caption makes one request. Errors carry no request text or provider detail.
func (c *CaptionClient) Caption(ctx context.Context, input types.CaptionRequest) (types.Caption, error) {
	if c == nil || c.endpoint == "" {
		return types.Caption{}, types.ErrAIUnavailable
	}
	body, err := json.Marshal(map[string]string{"brief": input.Brief, "draft": input.Draft, "tone": input.Tone, "language": input.Language})
	if err != nil {
		return types.Caption{}, types.ErrAIUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return types.Caption{}, types.ErrAIUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	res, err := c.client.Do(req)
	if err != nil {
		return types.Caption{}, types.ErrAIUnavailable
	}
	defer res.Body.Close()
	var out struct {
		Text      string `json:"text"`
		Simulated bool   `json:"simulated"`
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if err != nil || res.StatusCode != http.StatusOK || json.Unmarshal(data, &out) != nil || strings.TrimSpace(out.Text) == "" {
		return types.Caption{}, types.ErrAIUnavailable
	}
	return types.Caption{Text: strings.TrimSpace(out.Text), Simulated: out.Simulated}, nil
}

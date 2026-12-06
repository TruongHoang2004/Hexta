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

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

// PreviewClient calls the AI service's internal preview endpoint: one synchronous candidate with no durable run, no
// live tools and nothing stored (tenant bot customization P3, the playbook playground). Every field of the answer is
// untrusted candidate data, like a run's.
type PreviewClient struct {
	endpoint, token string
	client          *http.Client
}

// NewPreviewClient reads the same internal AI HTTP address and token as the consultant client. Unconfigured, it fails
// safely when used.
func NewPreviewClient(cfg *config.Config) (*PreviewClient, error) {
	if cfg == nil {
		return nil, errors.New("AI configuration required")
	}
	endpoint := strings.TrimRight(cfg.AI.ConsultURL, "/")
	if endpoint == "" && cfg.AI.InternalToken == "" {
		return &PreviewClient{}, nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.TrimSpace(cfg.AI.InternalToken) == "" {
		return nil, errors.New("invalid internal AI configuration")
	}
	u.Path = strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/internal/v1/consult") + "/internal/v1/preview"
	u.RawPath = ""
	timeout := cfg.AI.Timeout
	if timeout <= 0 || timeout > 120 {
		timeout = 60
	}
	return &PreviewClient{endpoint: u.String(), token: cfg.AI.InternalToken, client: &http.Client{Timeout: time.Duration(timeout) * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type previewScript struct {
	ID      string `json:"id"`
	Trigger string `json:"trigger"`
	Text    string `json:"text"`
	Active  bool   `json:"active"`
}

type previewMessage struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type previewRequest struct {
	Message              string           `json:"message"`
	Scripts              []previewScript  `json:"scripts"`
	History              []previewMessage `json:"history"`
	Constraints          []string         `json:"constraints"`
	AllowGeneration      bool             `json:"allow_generation"`
	AllowKnowledgeAnswer bool             `json:"allow_knowledge_answer"`
	TenantID             string           `json:"tenant_id"`
	KnowledgeTags        []string         `json:"knowledge_tags"`
}

type previewResult struct {
	Simulated            bool     `json:"simulated"`
	Route                string   `json:"route"`
	Text                 *string  `json:"text"`
	ScriptID             *string  `json:"script_id"`
	Reason               string   `json:"reason"`
	Confidence           float64  `json:"confidence"`
	CandidateKind        string   `json:"candidate_kind"`
	CitedSourceIDs       []string `json:"cited_source_ids"`
	NeedsHuman           bool     `json:"needs_human"`
	HandoffReason        string   `json:"handoff_reason"`
	RequiresReview       bool     `json:"requires_review"`
	Router               string   `json:"router"`
	RouterModel          string   `json:"router_model"`
	RouteProbability     float64  `json:"route_probability"`
	RouterFallbackReason string   `json:"router_fallback_reason"`
	CustomerIntent       string   `json:"customer_intent"`
}

// Preview asks for one candidate. The request's run and turn identities are ignored: nothing is stored or resumed.
func (c *PreviewClient) Preview(ctx context.Context, input types.AIRunRequest) (types.AIRun, error) {
	if c.client == nil {
		return types.AIRun{}, types.ErrAIUnavailable
	}
	// Lists are never null: the AI service rejects null for a list field (422).
	body := previewRequest{Message: input.Message, Constraints: append([]string{}, input.Constraints...), AllowGeneration: input.AllowGeneration,
		AllowKnowledgeAnswer: input.AllowKnowledgeAnswer, TenantID: input.TenantID, Scripts: []previewScript{}, History: []previewMessage{},
		KnowledgeTags: append([]string{}, input.KnowledgeTags...)}
	for _, script := range input.Scripts {
		body.Scripts = append(body.Scripts, previewScript{ID: script.ID, Trigger: script.Trigger, Text: script.Text, Active: true})
	}
	for _, item := range input.History {
		body.History = append(body.History, previewMessage{Role: item.Role, Text: item.Text})
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return types.AIRun{}, errors.New("invalid AI request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(encoded))
	if err != nil {
		return types.AIRun{}, errors.New("invalid AI request")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.client.Do(req)
	if err != nil {
		return types.AIRun{}, types.ErrAIUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return types.AIRun{}, types.ErrAIUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return types.AIRun{}, errors.New("invalid AI response")
	}
	var out previewResult
	if json.Unmarshal(data, &out) != nil {
		return types.AIRun{}, errors.New("invalid AI response")
	}
	run := types.AIRun{Status: types.AIRunSucceeded, Route: out.Route, Reason: out.Reason, Confidence: out.Confidence, CandidateKind: out.CandidateKind,
		CitedSourceIDs: out.CitedSourceIDs, NeedsHuman: out.NeedsHuman, HandoffReason: out.HandoffReason, RequiresReview: out.RequiresReview,
		Router: out.Router, RouterModel: out.RouterModel, RouteProbability: out.RouteProbability, RouterFallbackReason: out.RouterFallbackReason,
		CustomerIntent: types.ValidCustomerIntent(out.CustomerIntent), Simulated: out.Simulated}
	if out.Text != nil {
		run.Text = *out.Text
	}
	if out.ScriptID != nil {
		run.ScriptID = *out.ScriptID
	}
	return run, nil
}

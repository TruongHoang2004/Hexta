// Package botaction is the bot worker's client for the bot action endpoints of the messaging command process (agent
// conversation migration P8d; owner decision Q2: bots use the same HTTP action contract as people). Every call mints a
// short-lived token for one tenant and one bot agent.
package botaction

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/bottoken"
)

var (
	// ErrStale: the turn changed since the bot's event (409 TURN_VERSION_CONFLICT); the result is dropped.
	ErrStale = errors.New("turn version changed")
	// ErrRefused: the action was refused for good (400/403/404/409): the bot no longer holds the turn, or its input
	// was invalid. Retrying does not help.
	ErrRefused = errors.New("bot action refused")
)

type Client struct {
	base   string
	signer *bottoken.Signer
	http   *http.Client
}

// New returns a client for the messaging command base URL (e.g. http://messaging-command:8082).
func New(baseURL string, signer *bottoken.Signer) (*Client, error) {
	if baseURL == "" || signer == nil {
		return nil, errors.New("bot action client needs the messaging command URL and the bot token secret")
	}
	return &Client{base: strings.TrimRight(baseURL, "/"), signer: signer, http: &http.Client{Timeout: 15 * time.Second}}, nil
}

type sendRequest struct {
	ExpectedTurnVersion  int64    `json:"expected_turn_version"`
	RequestID            string   `json:"request_id"`
	Route                string   `json:"route"`
	Source               string   `json:"source,omitempty"`
	ScriptVersionID      string   `json:"script_version_id,omitempty"`
	AIRunID              string   `json:"ai_run_id,omitempty"`
	Text                 string   `json:"text,omitempty"`
	Reason               string   `json:"reason,omitempty"`
	HandoffReason        string   `json:"handoff_reason,omitempty"`
	CitedSourceIDs       []string `json:"cited_source_ids,omitempty"`
	RequiresReview       bool     `json:"requires_review"`
	Simulated            bool     `json:"simulated"`
	Router               string   `json:"router,omitempty"`
	RouterFallbackReason string   `json:"router_fallback_reason,omitempty"`
	RouteProbability     float64  `json:"route_probability"`
	Confidence           float64  `json:"confidence"`
	CustomerIntent       string   `json:"customer_intent,omitempty"`
	PlaybookHash         string   `json:"playbook_hash,omitempty"`
	RuleIDs              []string `json:"rule_ids,omitempty"`
	InputTokens          int64    `json:"input_tokens,omitempty"`
	OutputTokens         int64    `json:"output_tokens,omitempty"`
	CachedInputTokens    int64    `json:"cached_input_tokens,omitempty"`
}

// SendResult is the outcome Go decided for the bot's candidate.
type SendResult struct {
	ProposalID     string `json:"proposal_id"`
	Status         string `json:"status"`
	DraftMessageID string `json:"draft_message_id"`
	SentMessageID  string `json:"sent_message_id"`
	Reason         string `json:"reason"`
}

// Send posts the bot agent's candidate for a turn.
func (c *Client) Send(ctx context.Context, tenant, agent, turn string, input types.BotSendInput) (*SendResult, error) {
	body := sendRequest{ExpectedTurnVersion: input.ExpectedVersion, RequestID: input.RequestID, Route: input.Route, Source: input.Source,
		ScriptVersionID: input.ScriptVersionID, AIRunID: input.AIRunID, Text: input.Text, Reason: truncate(input.Reason, 64), HandoffReason: input.HandoffReason,
		CitedSourceIDs: input.CitedSourceIDs, RequiresReview: input.RequiresReview, Simulated: input.Simulated, Router: truncate(input.Router, 32),
		RouterFallbackReason: truncate(input.RouterFallbackReason, 64), RouteProbability: clamp(input.RouteProbability), Confidence: clamp(input.Confidence),
		CustomerIntent: types.ValidCustomerIntent(input.CustomerIntent), PlaybookHash: input.PlaybookHash, RuleIDs: input.RuleIDs,
		InputTokens: input.Usage.InputTokens, OutputTokens: input.Usage.OutputTokens, CachedInputTokens: input.Usage.CachedInputTokens}
	var result SendResult
	if err := c.post(ctx, tenant, agent, "/turns/"+turn+"/actions/send", body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// Handoff hands the bot's conversation to the team queue with a bot handoff reason.
func (c *Client) Handoff(ctx context.Context, tenant, agent, turn string, expectedVersion int64, reason string) error {
	return c.post(ctx, tenant, agent, "/turns/"+turn+"/actions/transfer", map[string]any{"expected_turn_version": expectedVersion, "reason": reason}, nil)
}

func (c *Client) post(ctx context.Context, tenant, agent, path string, body, out any) error {
	token, err := c.signer.Mint(tenant, agent, time.Minute)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/v1/bot/tenants/"+tenant+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	switch {
	case res.StatusCode == http.StatusOK:
		if out == nil {
			return nil
		}
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(payload, &envelope); err != nil {
			return err
		}
		return json.Unmarshal(envelope.Data, out)
	case res.StatusCode == http.StatusConflict && bytes.Contains(payload, []byte(types.TurnVersionConflictCode)):
		return ErrStale
	case res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusConflict:
		return fmt.Errorf("%w (status %d)", ErrRefused, res.StatusCode)
	default:
		// 401/5xx and network errors are retried by the worker; no response body is logged.
		return fmt.Errorf("bot action failed with status %d", res.StatusCode)
	}
}

func truncate(value string, limit int) string {
	if len(value) > limit {
		return value[:limit]
	}
	return value
}

func clamp(value float64) float64 { return min(max(value, 0), 1) }

package dto

import "time"

// StatsQuery is the raw tenant statistics query; the controller parses the timestamps.
type StatsQuery struct {
	From         string `form:"from" validate:"omitempty,max=64"`
	To           string `form:"to" validate:"omitempty,max=64"`
	ConnectionID string `form:"connection_id" validate:"omitempty,uuid"`
	BotID        string `form:"bot_id" validate:"omitempty,uuid"`
	Granularity  string `form:"granularity" validate:"omitempty,oneof=hour day"`
	Timezone     string `form:"tz" validate:"omitempty,max=64"`
}

type StatsFiltersResponse struct {
	// From and To are the interval actually read: the request widened to whole UTC hours.
	From         time.Time `json:"from"`
	To           time.Time `json:"to"`
	ConnectionID *string   `json:"connection_id"`
	BotID        *string   `json:"bot_id"`
	Granularity  string    `json:"granularity" enums:"hour,day"`
	Timezone     string    `json:"timezone"`
}

// StatsTotalsResponse holds every measure of one interval or bucket.
type StatsTotalsResponse struct {
	InboundMessages  int64 `json:"inbound_messages"`
	OutboundMessages int64 `json:"outbound_messages"`
	// FailedMessages are outbound messages whose delivery failed.
	FailedMessages int64 `json:"failed_messages"`
	// NewConversations counts threads created (new customers); ClosedConversations counts sessions closed.
	NewConversations    int64 `json:"new_conversations"`
	ClosedConversations int64 `json:"closed_conversations"`
	// ActiveCustomers counts distinct customers who wrote in the interval or bucket.
	ActiveCustomers int64 `json:"active_customers"`
	// Handoffs are replies handed to staff. AISent includes AIAutoSent, the AI answers sent without staff review.
	Handoffs    int64 `json:"handoffs"`
	AISent      int64 `json:"ai_sent"`
	AIAutoSent  int64 `json:"ai_auto_sent"`
	AIDiscarded int64 `json:"ai_discarded"`
	// AIErrors are AI runs that failed or timed out. AIHeld approximates the answers a guardrail kept for staff review.
	AIErrors int64 `json:"ai_errors"`
	AIHeld   int64 `json:"ai_held"`
	// FirstResponseAvgMs is the mean time from a session's first customer message to its first reply, over
	// FirstResponseCount sessions; 0 when none was measured.
	FirstResponseAvgMs int64 `json:"first_response_avg_ms"`
	FirstResponseCount int64 `json:"first_response_count"`
	// Tokens, never money. AICachedInputTokens is the part of AIInputTokens served from the provider's prompt cache.
	AIInputTokens       int64 `json:"ai_input_tokens"`
	AIOutputTokens      int64 `json:"ai_output_tokens"`
	AICachedInputTokens int64 `json:"ai_cached_input_tokens"`
}

type StatsPointResponse struct {
	// Bucket is the start of the hour or local day, in the requested time zone.
	Bucket time.Time `json:"bucket"`
	StatsTotalsResponse
}

type StatsResponse struct {
	Filters StatsFiltersResponse `json:"filters"`
	// Current covers the filtered interval; Previous the interval of equal length right before it.
	Current  StatsTotalsResponse  `json:"current"`
	Previous StatsTotalsResponse  `json:"previous"`
	Series   []StatsPointResponse `json:"series"`
	// OpenConversations is a live count now, not part of the rollup; 0 with bot_scoped.
	OpenConversations int64 `json:"open_conversations"`
	// BotScoped is true when bot_id narrowed the read. Customer messages, conversation counts and customers belong to
	// no bot, so they read 0 and clients should hide them.
	BotScoped bool `json:"bot_scoped"`
	// ComputedThrough is the hour the rollup has reached; figures after it are not counted yet. Null before the first run.
	ComputedThrough *time.Time `json:"computed_through"`
}

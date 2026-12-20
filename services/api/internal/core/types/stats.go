package types

import "time"

// Tenant statistics (EPIC-012). Counts come from hourly rollup rows the stats worker derives from the conversation
// tables; a number is therefore as fresh as StatsResult.ComputedThrough says, never live.

// Statistics granularities and bounds.
const (
	StatsGranularityHour = "hour"
	StatsGranularityDay  = "day"
	// StatsMaxRange bounds one request; StatsMaxHourlyRange bounds a request that asks for hourly points.
	StatsMaxRange       = 93 * 24 * time.Hour
	StatsMaxHourlyRange = 7 * 24 * time.Hour
	// StatsDefaultRange is the interval read when the caller gives none.
	StatsDefaultRange = 7 * 24 * time.Hour
)

// StatsFilter narrows a statistics read. From and To are a half-open interval [From, To) in UTC; the read floors From
// and ceils To to whole UTC hours, the rollup resolution. ConnectionID and BotID are the IDs the owner sees in the app (a channel connection from
// the Channels page and a bot from Bots), resolved to conversation-context rows by the store. Timezone is an IANA name
// used only to cut day buckets.
type StatsFilter struct {
	From, To     time.Time
	ConnectionID string
	BotID        string
	Granularity  string
	Timezone     string
}

// StatsTotals is the sum of the rollup over an interval. The AI counts are by creation hour of the reply proposal and
// reflect its status when the worker last recomputed that hour.
type StatsTotals struct {
	InboundMessages, OutboundMessages, FailedMessages int64
	// NewConversations counts threads created (new customers); ClosedConversations counts sessions (turns) closed.
	NewConversations, ClosedConversations int64
	// ActiveCustomers counts distinct customers (threads) that wrote in the interval.
	ActiveCustomers int64
	// Handoffs are replies handed to staff; AISent includes AIAutoSent, AI answers sent without staff review.
	Handoffs, AISent, AIAutoSent, AIDiscarded int64
	// AIErrors are AI runs that failed or timed out; AIHeld are AI candidates a guardrail kept for staff review
	// (internal id in text, playbook rule). AIHeld is an approximation: guardrail verdicts are not persisted.
	AIErrors, AIHeld int64
	// FirstResponseMsSum over FirstResponseCount sessions gives the mean time to the first reply.
	FirstResponseMsSum, FirstResponseCount int64
	// Tokens, never money: a price changes, a count does not.
	AIInputTokens, AIOutputTokens, AICachedInputTokens int64
}

// FirstResponseAvgMs is the mean time to first reply in milliseconds, 0 when no session was measured.
func (t StatsTotals) FirstResponseAvgMs() int64 {
	if t.FirstResponseCount == 0 {
		return 0
	}
	return t.FirstResponseMsSum / t.FirstResponseCount
}

// StatsPoint is the totals of one bucket; Bucket is the bucket's start instant in the requested timezone.
type StatsPoint struct {
	Bucket time.Time
	StatsTotals
}

// StatsScope is a StatsFilter resolved against the conversation tables. NoMatch means a requested channel or bot has
// no row in the tenant, so every figure is zero. BotScoped narrows to what a bot made: inbound messages, conversation
// counts and customers belong to no bot, so they read zero and the caller must say so.
type StatsScope struct {
	ConnectionIDs []string
	BotAgentID    string
	NoMatch       bool
	BotScoped     bool
}

// StatsResult is the statistics read for one tenant.
type StatsResult struct {
	Filter StatsFilter
	// Current covers [Filter.From, Filter.To); Previous covers the same length immediately before it.
	Current, Previous StatsTotals
	Series            []StatsPoint
	// OpenConversations is a live count of open sessions now (not rolled up); 0 and meaningless when BotScoped.
	OpenConversations int64
	// BotScoped is true when the read was narrowed to one bot; see StatsScope.
	BotScoped bool
	// ComputedThrough is the hour the rollup has reached; nil until the worker has run once.
	ComputedThrough *time.Time
}

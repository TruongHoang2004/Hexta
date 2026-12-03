package types

import "time"

// ReplyBaseline is the read-only baseline of the bot reply flow over one window, used to compare the agent-based
// conversation migration (EPIC-009) against the current reply router. Durations are milliseconds. It is operator
// tooling output only; no request path reads it.
type ReplyBaseline struct {
	// Tenant is the workspace the report covers; empty means every tenant.
	Tenant string    `json:"tenant"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`

	// Proposals counts router jobs created in the window (customer-triggered and person-requested).
	Proposals ReplyProposalCounts `json:"proposals"`
	// Outcomes counts the window's jobs by current status; OutcomesByRoute splits them by route ("none" when the job
	// has no route, e.g. superseded before a decision).
	Outcomes        map[string]int64            `json:"outcomes"`
	OutcomesByRoute map[string]map[string]int64 `json:"outcomes_by_route"`
	// AutoSent counts automatic bot sends by route; Sent splits staff-sent proposals by whether staff edited them.
	AutoSent ReplyAutoSent  `json:"auto_sent"`
	Sent     ReplySentEdits `json:"staff_sent"`

	// InboundToDecision is the customer message (its source time) to the router decision, over customer-triggered
	// jobs whose decision time is exact: auto_sent (bot message time) and pending, handed_off, no_candidate (last
	// update). Sent, discarded and superseded jobs are excluded: their last update is a later staff or supersede step.
	InboundToDecision ReplyLatency `json:"inbound_to_decision_ms"`
	// InboundToReply is the customer message to the reply that came from a proposal, by who sent it.
	InboundToReply map[string]ReplyLatency `json:"inbound_to_reply_ms"`

	// Handoff rate: router handoffs among decided customer-triggered jobs (a job superseded after its decision
	// still counts as decided).
	DecidedCustomerJobs int64   `json:"decided_customer_jobs"`
	RouterHandoffs      int64   `json:"router_handoffs"`
	HandoffRate         float64 `json:"handoff_rate"`
	// HandoffsByReason counts every audited handoff in the window by needs_human_reason, by bot and by staff.
	HandoffsByReason map[string]ReplyHandoffCount `json:"handoffs_by_reason"`
	// OpenTurnsByNeedsHumanReason is a snapshot at report time of open turns waiting for a person ("none" when
	// needs_human was raised without a reason, e.g. a new turn with the bot off).
	OpenTurnsByNeedsHumanReason map[string]int64 `json:"open_turns_by_needs_human_reason"`
}

type ReplyProposalCounts struct {
	Total             int64 `json:"total"`
	CustomerTriggered int64 `json:"customer_triggered"`
	PersonRequested   int64 `json:"person_requested"`
}

type ReplyAutoSent struct {
	Total   int64            `json:"total"`
	ByRoute map[string]int64 `json:"by_route"`
}

type ReplySentEdits struct {
	Edited   int64 `json:"edited"`
	Unedited int64 `json:"unedited"`
	Unknown  int64 `json:"unknown"`
}

type ReplyLatency struct {
	Count int64   `json:"count"`
	P50   float64 `json:"p50"`
	P90   float64 `json:"p90"`
	Avg   float64 `json:"avg"`
	Max   float64 `json:"max"`
}

type ReplyHandoffCount struct {
	Bot   int64 `json:"bot"`
	Staff int64 `json:"staff"`
}

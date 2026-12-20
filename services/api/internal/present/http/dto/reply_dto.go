package dto

import "time"

// AIAnswerReadiness reports staff review of AI answers over the last window_days: reviewed (sent or discarded),
// accepted (sent unedited) and their rate, against the minimums needed to enable automatic AI answers. auto_sent_24h
// is how many AI answers the bot sent itself in the last 24 hours (capped at daily_limit).
type AIAnswerReadiness struct {
	Ready               bool    `json:"ready"`
	Reviewed            int64   `json:"reviewed"`
	Accepted            int64   `json:"accepted"`
	AcceptRate          float64 `json:"accept_rate"`
	MinReviewed         int64   `json:"min_reviewed"`
	MinAcceptRate       float64 `json:"min_accept_rate"`
	WindowDays          int     `json:"window_days"`
	AutoSent24h         int64   `json:"auto_sent_24h"`
	DailyLimit          int64   `json:"daily_limit"`
	MinConfidence       float64 `json:"min_confidence"`
	MinRouteProbability float64 `json:"min_route_probability"`
}

// ReplyProposal is a bot reply proposal shown on the Desk. turn_id is the session it was written for; stale=true means
// that session has closed: it can never be sent. status routing means the bot is still preparing it (no text yet).
type ReplyProposal struct {
	ID              string `json:"id"`
	TurnID          string `json:"turn_id"`
	Status          string `json:"status" enums:"routing,pending,sent,auto_sent,discarded,superseded,handed_off,no_candidate"`
	Route           string `json:"route,omitempty" enums:"script,answer,clarify,handoff"`
	Source          string `json:"source,omitempty" enums:"script,ai"`
	ScriptVersionID string `json:"script_version_id,omitempty"`
	ScriptName      string `json:"script_name,omitempty"`
	ScriptVersion   int64  `json:"script_version,omitempty"`
	AIRunID         string `json:"ai_run_id,omitempty"`
	Text            string `json:"text,omitempty"`
	Reason          string `json:"reason,omitempty"`
	Stale           bool   `json:"stale"`
	// RequestedBy is set when a person asked for this proposal (regenerate).
	RequestedBy string `json:"requested_by,omitempty"`
	// Citations are the knowledge records an AI-written answer relies on. Such an answer (route answer, source ai)
	// waits for staff review unless the tenant opted in to automatic AI answers and it passed every gate.
	Citations []ProposalCitation `json:"citations,omitempty"`
	// DraftMessageID is the draft holding this proposal's candidate for review (status pending, and kept after
	// it was decided); approve or reject it with the draft actions.
	DraftMessageID string    `json:"draft_message_id,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// ProposalCitation is one knowledge source cited by an AI answer. label is the source's current name (product
// name, document title or script name); it is empty when the source no longer exists or kind is fact.
type ProposalCitation struct {
	SourceID string `json:"source_id"`
	Kind     string `json:"kind" enums:"product,document,script,fact"`
	Label    string `json:"label,omitempty"`
}

// ApproveDraftRequest approves a draft: omit text to send it as-is, or pass the edited text. Retrying with the same
// client_message_id replays the sent message.
type ApproveDraftRequest struct {
	// ExpectedTurnVersion is the version of the draft's session as the reviewer saw it; a different current version is a
	// 409 TURN_VERSION_CONFLICT whose data is the current session.
	ExpectedTurnVersion int64  `json:"expected_turn_version" validate:"min=1"`
	ClientMessageID     string `json:"client_message_id" validate:"required,uuid"`
	Text                string `json:"text" validate:"omitempty,max=2000"`
}

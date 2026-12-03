package dto

import "time"

// ReplySettingsResponse is the tenant's bot reply mode. off (the default) keeps the bot from running: new
// conversations wait for staff. configured=false means the owner never saved a mode; reply_mode then reads as off.
type ReplySettingsResponse struct {
	ReplyMode  string `json:"reply_mode" enums:"off,suggest,auto_send"`
	Configured bool   `json:"configured"`
	// AutoSendAnswers: in auto_send mode the bot also sends templated AI price/stock answers itself (owner opt-in).
	AutoSendAnswers bool `json:"auto_send_answers"`
	// AIAnswers is the readiness bar the opt-in requires and the current staff review results.
	AIAnswers AIAnswerReadiness `json:"ai_answers"`
	Version   int64             `json:"version"`
	UpdatedAt *time.Time        `json:"updated_at,omitempty"`
}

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

// UpdateReplySettingsRequest changes the reply mode; expected_version is the version last read (0 before the
// first save).
type UpdateReplySettingsRequest struct {
	ReplyMode       string `json:"reply_mode" validate:"required,oneof=off suggest auto_send" enums:"off,suggest,auto_send"`
	ExpectedVersion int64  `json:"expected_version" validate:"min=0"`
	// AutoSendAnswers changes the AI answer opt-in (omit to keep it). true requires reply_mode auto_send and a ready
	// review bar (409 otherwise); any other mode clears it.
	AutoSendAnswers *bool `json:"auto_send_answers,omitempty"`
}

// ReplyProposal is a bot reply proposal shown on the Desk. stale=true means conversation control changed after it
// was created: it can never be sent. status routing means the bot is still preparing it (no text yet).
type ReplyProposal struct {
	ID                string `json:"id"`
	TurnID            string `json:"turn_id"`
	Status            string `json:"status" enums:"routing,pending,sent,auto_sent,discarded,superseded,handed_off,no_candidate"`
	Route             string `json:"route,omitempty" enums:"script,answer,clarify,handoff"`
	Source            string `json:"source,omitempty" enums:"script,ai"`
	ScriptVersionID   string `json:"script_version_id,omitempty"`
	ScriptName        string `json:"script_name,omitempty"`
	ScriptVersion     int64  `json:"script_version,omitempty"`
	AIRunID           string `json:"ai_run_id,omitempty"`
	Text              string `json:"text,omitempty"`
	Reason            string `json:"reason,omitempty"`
	ControlGeneration int64  `json:"control_generation"`
	Stale             bool   `json:"stale"`
	// RequestedBy is set when a person asked for this proposal (regenerate).
	RequestedBy string `json:"requested_by,omitempty"`
	// Citations are the knowledge records an AI-written answer relies on. Such an answer (route answer, source ai)
	// waits for staff review unless the tenant opted in to automatic AI answers and it passed every gate.
	Citations []ProposalCitation `json:"citations,omitempty"`
	CreatedAt time.Time          `json:"created_at"`
}

// ProposalCitation is one knowledge source cited by an AI answer. label is the source's current name (product
// name, document title or script name); it is empty when the source no longer exists or kind is fact.
type ProposalCitation struct {
	SourceID string `json:"source_id"`
	Kind     string `json:"kind" enums:"product,document,script,fact"`
	Label    string `json:"label,omitempty"`
}

// SendProposalRequest sends a pending proposal: omit text to send it as-is, or pass the edited text. Retrying with
// the same client_message_id replays the original message.
type SendProposalRequest struct {
	ClientMessageID string `json:"client_message_id" validate:"required,uuid"`
	Text            string `json:"text" validate:"omitempty,max=2000"`
}

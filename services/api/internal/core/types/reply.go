package types

import (
	"errors"
	"time"
)

// Reply modes (MVP 5 FR-5.1, owner decision 2026-11-26). The owner chooses how much the bot may do alone while a
// turn is under bot handling.
const (
	// ReplyModeOff is the default for every tenant: new turns wait for staff and the bot never runs. A customer
	// message on a turn still under bot handling hands it to staff (HandoffReasonBotOff).
	ReplyModeOff = "off"
	// ReplyModeSuggest: the bot only proposes; nothing reaches the customer until a sale sends it.
	ReplyModeSuggest = "suggest"
	// ReplyModeAutoSend: the bot sends script answers and clarifying questions itself while the turn is BOT_ACTIVE.
	// AI-written answers wait for staff review unless the owner opted in to AutoSendAnswers (see AutoAnswerPolicy).
	ReplyModeAutoSend = "auto_send"

	// HandoffReasonBotOff is the handoff reason when a customer writes on a bot-handled turn while the bot is off.
	HandoffReasonBotOff = "bot_off"

	// BotActorID is the actor recorded for bot-authored messages, routing jobs and router transitions.
	BotActorID = "system:bot"

	// DeliveryCancelledReason marks an automatic send cancelled before dispatch because control changed.
	DeliveryCancelledReason = "cancelled"
)

// ReplySettings is a tenant's bot reply configuration. Configured is false while the owner has never saved it;
// the mode then reads as off.
type ReplySettings struct {
	TenantID, Mode, UpdatedBy string
	Configured                bool
	// AutoSendAnswers is the owner's opt-in to automatic sending of templated AI price answers (auto_send mode only).
	AutoSendAnswers bool
	// AutoSendWrittenAnswers is the owner's opt-in (2026-12-04, replaces D2 for opted-in tenants) to automatic sending
	// of model-written AI answers, including answers built on live tools (auto_send mode only).
	AutoSendWrittenAnswers bool
	Version                int64
	UpdatedAt              time.Time
}

// BotOn reports whether the bot may handle turns (suggest or auto_send).
func (s ReplySettings) BotOn() bool { return s.Mode == ReplyModeSuggest || s.Mode == ReplyModeAutoSend }

// ValidReplyMode reports whether mode is one of the reply modes.
func ValidReplyMode(mode string) bool {
	return mode == ReplyModeOff || mode == ReplyModeSuggest || mode == ReplyModeAutoSend
}

// ReplySettingsUpdate is the owner's change with its optimistic version (0 when never configured).
type ReplySettingsUpdate struct {
	Mode            string
	ExpectedVersion int64
	// AutoSendAnswers changes the AI answer opt-in; nil keeps it (it is always cleared outside auto_send).
	AutoSendAnswers *bool
	// AutoSendWrittenAnswers changes the written answer opt-in; nil keeps it (cleared outside auto_send).
	AutoSendWrittenAnswers *bool
}

// Auto-send policy for AI-written answers (owner decision 2026-11-30, replacing D2 for opted-in tenants). The values
// are PROPOSAL defaults chosen before any live measurement; tune them from the answer eval and suggest-mode data.
const (
	// AutoAnswerWindow is the period of staff-reviewed AI answers the readiness bar looks at.
	AutoAnswerWindow = 30 * 24 * time.Hour
	// AutoAnswerMinAcceptRate is the share of reviewed AI answers staff sent unedited.
	AutoAnswerMinAcceptRate = 0.85
	// AutoAnswerMinConfidence is the answer model's own confidence an auto-sent answer needs.
	AutoAnswerMinConfidence = 0.85
	// AutoAnswerMinRouteProbability is the Jev routing probability an auto-sent answer needs.
	AutoAnswerMinRouteProbability = 0.8
	// AutoAnswerDailyLimit caps AI answers the bot sends by itself per tenant in any 24 hours; more wait for staff.
	AutoAnswerDailyLimit = 100
)

// AutoAnswerMinReviewed is how many AI answers staff must have reviewed (sent or discarded) in the window. The
// deployment may lower it for a demo (REPLY_AUTO_ANSWER_MIN_REVIEWED, see SetAutoAnswerMinReviewed); the accept rate
// is fixed.
var AutoAnswerMinReviewed int64 = 30

// Bounds of the deployment override of AutoAnswerMinReviewed.
const (
	AutoAnswerMinReviewedFloor   = 5
	AutoAnswerMinReviewedCeiling = 1000
)

// SetAutoAnswerMinReviewed applies the deployment override at startup; values outside the bounds are refused.
func SetAutoAnswerMinReviewed(value int64) bool {
	if value < AutoAnswerMinReviewedFloor || value > AutoAnswerMinReviewedCeiling {
		return false
	}
	AutoAnswerMinReviewed = value
	return true
}

// AIAnswerStats counts a tenant's decided AI answers: Reviewed (sent or discarded by staff since the window start),
// Accepted (sent unedited) and AutoSent (sent by the bot in the last 24 hours).
type AIAnswerStats struct {
	Reviewed, Accepted, AutoSent int64
}

// AcceptRate is Accepted/Reviewed (0 without reviews).
func (s AIAnswerStats) AcceptRate() float64 {
	if s.Reviewed == 0 {
		return 0
	}
	return float64(s.Accepted) / float64(s.Reviewed)
}

// Ready reports whether staff review results meet the bar for enabling automatic AI answers.
func (s AIAnswerStats) Ready() bool {
	return s.Reviewed >= AutoAnswerMinReviewed && s.AcceptRate() >= AutoAnswerMinAcceptRate
}

// ReplySettingsView is the settings with the AI answer readiness the owner sees before opting in.
type ReplySettingsView struct {
	ReplySettings
	Stats AIAnswerStats
}

// Proposal statuses. routing is a durable router job; pending is a proposal waiting for a sale. The rest are terminal.
const (
	ProposalRouting     = "routing"
	ProposalPending     = "pending"
	ProposalSent        = "sent"
	ProposalAutoSent    = "auto_sent"
	ProposalDiscarded   = "discarded"
	ProposalSuperseded  = "superseded"
	ProposalHandedOff   = "handed_off"
	ProposalNoCandidate = "no_candidate"
)

// Router routes and candidate sources.
const (
	RouteScript  = "script"
	RouteAnswer  = "answer"
	RouteClarify = "clarify"
	RouteHandoff = "handoff"

	SourceScript = "script"
	SourceAI     = "ai"
)

// ReplyProposal is one router job and, once routed, its candidate. ControlGeneration and ContextRevision are the
// turn basis it was created under; ScriptVersionID or AIRunID names its source.
type ReplyProposal struct {
	ID, TenantID, ThreadID, TurnID, TriggerMessageID string
	ControlGeneration, ContextRevision               int64
	Status, Route, Source, ScriptVersionID, AIRunID  string
	Text, Reason, RequestedBy, DecidedBy             string
	SentMessageID                                    string
	// Edited reports, for a proposal staff sent, whether they changed the text (nil when not recorded).
	Edited *bool
	// CitedSourceIDs are the knowledge sources of an AI answer (empty for scripts and handoffs).
	CitedSourceIDs []string
	// DraftMessageID is the draft message holding the candidate for review (set when the proposal became pending).
	DraftMessageID string
	// BotAgentID is the bot agent that made this decision (channel routing plan A4); empty for older records.
	BotAgentID string
	// Usage is the token use of the AI run behind this proposal (zero for scripts, handoffs without a run and
	// records older than tenant statistics). It is informational: no decision reads it.
	Usage                TokenUsage
	Attempts             int
	AvailableAt          time.Time
	Version              int64
	CreatedAt, UpdatedAt time.Time
}

// Stale reports whether the turn's control changed (or it closed) since the proposal was created. A stale proposal
// can never be sent; this is the control-generation fence for bot output.
func (p ReplyProposal) Stale(turn MessagingTurn) bool {
	return turn.ID != p.TurnID || turn.Lifecycle != TurnOpen || turn.ControlGeneration != p.ControlGeneration
}

// ProposalRef names one due routing job.
type ProposalRef struct{ TenantID, ThreadID, ProposalID string }

// ProposalView is a proposal with its derived staleness for the Desk.
type ProposalView struct {
	Proposal ReplyProposal
	Stale    bool
	// ScriptName and ScriptVersion label a script source; empty when the source is AI or the script is unknown.
	ScriptName    string
	ScriptVersion int64
	// Citations label the proposal's cited knowledge sources for staff review.
	Citations []ProposalCitation
}

// ProposalCitation is one cited knowledge source: Kind is product, document, script or fact; Label is the source's
// current name (empty when it no longer exists or is a fact).
type ProposalCitation struct {
	SourceID, Kind, Label string
}

// ProposalSendInput sends a pending proposal as-is (empty Text) or edited.
type ProposalSendInput struct {
	ClientMessageID, Text string
}

// Bot actions (agent conversation migration P8a). A bot agent acts through the same action contract as people, with a
// credential scoped to its tenant and agent: it sends its candidate for the turn's newest customer message, and Go
// applies the router's decision rules (review policy, auto-send gates, fencing) before anything reaches the customer.

// BotSendInput is a bot agent's candidate at the turn version it saw. RequestID identifies the bot's decision
// (idempotent: a retry returns the first outcome); it becomes the proposal ID. Every field is untrusted.
type BotSendInput struct {
	ExpectedVersion int64
	// CustomerIntent is the bot's reading of what the customer wants; an unknown value is ignored.
	CustomerIntent string
	// PlaybookHash and RuleIDs trace the playbook content and rules behind the candidate (audit only; malformed
	// values are dropped).
	PlaybookHash                                                         string
	RuleIDs                                                              []string
	RequestID                                                            string
	Route, Source, ScriptVersionID, AIRunID, Text, Reason, HandoffReason string
	CitedSourceIDs                                                       []string
	RequiresReview, Simulated                                            bool
	Router, RouterFallbackReason                                         string
	RouteProbability, Confidence                                         float64
	// RequestedBy is set when the bot answers a member's ask-bot request (P9b): the candidate is drafted for that
	// member even on a turn they hold, and never sent automatically.
	RequestedBy string
	// Usage is the bot's report of the AI tokens the candidate cost. It is untrusted and informational only (it feeds
	// tenant statistics); the service bounds it before storing.
	Usage TokenUsage
}

// BotSendResult is the outcome Go decided: Status is the proposal status (pending: a draft waits for review;
// auto_sent: sent; handed_off: the turn waits for staff; superseded or no_candidate: nothing happened).
type BotSendResult struct {
	ProposalID, Status, DraftMessageID, SentMessageID, Reason string
	Turn                                                      MessagingTurn
}

// DraftApproveInput approves a draft as-is (empty Text) or edited, at the turn version the reviewer saw.
type DraftApproveInput struct {
	ClientMessageID, Text string
	ExpectedVersion       int64
}

// ReplyCandidate is the router decision for one customer message. It is untrusted until Go applies its gates.
type ReplyCandidate struct {
	Route, Source, ScriptVersionID, AIRunID, Text string
	// CustomerIntent labels the conversation (one of CustomerIntents, or empty); it never changes the decision.
	CustomerIntent string
	// PlaybookHash and RuleIDs trace which published playbook content and which of its rules shaped the decision
	// (tenant bot customization P4). They only go into the audit log.
	PlaybookHash string
	RuleIDs      []string
	// HandoffReason is a messaging handoff reason code when Route is handoff.
	HandoffReason string
	// Reason is a safe decision category kept on the proposal for review.
	Reason string
	// CitedSourceIDs are the validated knowledge sources an AI answer relies on, shown to staff with the proposal.
	CitedSourceIDs []string
	// RequiresReview marks model-authored text that must wait for staff unless the AI answer policy allows it.
	RequiresReview bool
	// Router metadata and the answer model's confidence, used only by the AI answer auto-send gate.
	Router, RouterFallbackReason string
	RouteProbability, Confidence float64
	Simulated                    bool
	// Usage is the token use of the AI run that produced the candidate (zero for scripts and static decisions).
	Usage TokenUsage
}

// AI run contract (transport-neutral mirror of the internal gRPC run).
const (
	AIRunQueued    = "queued"
	AIRunRunning   = "running"
	AIRunSucceeded = "succeeded"
	AIRunFailed    = "failed"
	AIRunCancelled = "cancelled"
)

// AIScript is an authorized active script snapshot item; ID is the script version ID.
type AIScript struct{ ID, Trigger, Text string }

// AIHistoryItem is one prior message: Role is user (customer) or assistant (bot/staff).
// AIHistoryItem is one earlier session message for the AI service; ID is the message id (UUIDv7).
type AIHistoryItem struct{ ID, Role, Text string }

// AIRunRequest asks the AI service for a candidate. RunID is the stable idempotency identity.
type AIRunRequest struct {
	TenantID, RunID, TurnID            string
	ContextRevision, ControlGeneration int64
	Message                            string
	Scripts                            []AIScript
	History                            []AIHistoryItem
	AllowGeneration                    bool
	// AllowKnowledgeAnswer opts into knowledge-grounded answers; they always come back with RequiresReview.
	AllowKnowledgeAnswer bool
	// Constraints carry the tenant owner's AI instructions (wording guidance only), already within the AI
	// contract's limits.
	Constraints []string
	// DisabledTools are the live tools the bot's playbook turns off for this run (empty: all are offered).
	DisabledTools []string
	// KnowledgeTags are the knowledge tag keys the bot's playbook limits knowledge to (empty: all knowledge).
	KnowledgeTags []string
}

// AIRun is the AI service's run state. Every field is untrusted candidate data.
type AIRun struct {
	RunID, Status, Route, Text, ScriptID, Reason, ErrorCode string
	// CustomerIntent is the router's untrusted reading of what the customer wants (validated with ValidCustomerIntent).
	CustomerIntent                     string
	ContextRevision, ControlGeneration int64
	// CandidateKind is script, generated, clarify or handoff (empty from older AI services).
	CandidateKind string
	// CitedSourceIDs are the knowledge sources the candidate relies on (product:<id>, document:<id>, script:<id>,
	// fact:<id>).
	CitedSourceIDs []string
	NeedsHuman     bool
	// HandoffReason is the AI's suggested handoff category; Go accepts only reasons it knows.
	HandoffReason string
	// RequiresReview marks model-authored text: it is never sent automatically.
	RequiresReview bool
	// Router metadata for review and diagnostics only (jev, deterministic, provider).
	Router, RouterModel, RouterFallbackReason string
	RouteProbability                          float64
	// Confidence is the candidate's confidence (the answer model's own for a knowledge answer).
	Confidence float64
	// Simulated marks an offline (fake provider) run; it is never sent automatically as an AI answer.
	Simulated bool
	// Usage is the provider token use the AI service reported (zero from older services).
	Usage TokenUsage
}

// TokenUsage is the token use of one AI run. CachedInputTokens is the part of InputTokens the provider served from its
// prompt cache. Hexta stores tokens, never money: a price changes, a count does not.
type TokenUsage struct {
	InputTokens, OutputTokens, CachedInputTokens int64
}

// MaxTokenUsage bounds each reported count so a faulty or hostile report cannot overflow later sums. It is far above
// any model's context window.
const MaxTokenUsage int64 = 100_000_000

// Bounded returns the usage with every count inside [0, MaxTokenUsage] and the cached part not above the input.
func (u TokenUsage) Bounded() TokenUsage {
	clamp := func(v int64) int64 { return min(max(v, 0), MaxTokenUsage) }
	u.InputTokens, u.OutputTokens, u.CachedInputTokens = clamp(u.InputTokens), clamp(u.OutputTokens), clamp(u.CachedInputTokens)
	u.CachedInputTokens = min(u.CachedInputTokens, u.InputTokens)
	return u
}

// ErrAIUnavailable means no AI service is configured; the router then hands the conversation to staff.
var ErrAIUnavailable = errors.New("AI service is not configured")

// ErrAIRunNotFound means the AI service holds no run with this ID: StartRun never reached it (or was lost before
// commit). StartRun is idempotent on the run ID, so the router may issue it again.
var ErrAIRunNotFound = errors.New("AI run not found")

// ErrAIRunConflict means the AI service already holds this run ID with different input. The router must not read
// that run as its answer; it hands the turn to staff.
var ErrAIRunConflict = errors.New("AI run ID was accepted with different input")

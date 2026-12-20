package types

import "time"

// Agent model foundation (agent-based conversation migration P2). Human and bot agents, teams and inboxes are
// stored and kept in sync with members, channel connections and the reply mode, but no conversation behavior reads
// them yet.
const (
	AgentTypeHuman = "human"
	AgentTypeBot   = "bot"

	AgentStatusActive   = "active"
	AgentStatusDisabled = "disabled"

	// ReviewPolicyRequired: the agent's replies wait for staff review (today's suggest mode).
	ReviewPolicyRequired = "required"
	ReviewPolicyNone     = "none"

	BotBrainAI     = "ai"
	BotBrainScript = "script"
	// BotBrainTeam is a team bot: the team's active members take the conversations (owner decision 2026-12-06).
	BotBrainTeam = "team"

	// DefaultTeamName and DefaultInboxName name the team and inbox every tenant gets.
	DefaultTeamName  = "Sales"
	DefaultInboxName = "Default"

	// Read bounds: agents grow with members (plus the bot); teams and inboxes are a handful per tenant.
	AgentListLimit = 500
	TeamListLimit  = 100
	InboxListLimit = 100
)

// Bot kinds (channel routing plan A1, owner decision 2026-12-04). A bot is a tenant's responder that Hexta can put in
// charge of a conversation; its kind is how it produces replies. Kinds are open-ended: adding one adds an entry to
// BotKinds (and to the agents_kind_check constraint). The conversation core never branches on the kind.
const (
	// BotKindPerson is a member answering in the inbox UI (a human agent).
	BotKindPerson = "person"
	// BotKindAI answers through the reply router and the AI runtime.
	BotKindAI = "ai"
	// BotKindScript answers with the tenant's scripts.
	BotKindScript = "script"
	// BotKindTeam is a team of one or more members (owner decision 2026-12-06: a person bot is a whole team): each new
	// conversation is assigned to its active member with the fewest open conversations.
	BotKindTeam = "team"
)

// BotKindSpec describes one bot kind.
type BotKindSpec struct {
	// Worker reports whether the bot worker produces this kind's replies; a person replies in the UI instead.
	Worker bool
}

// BotKinds is the registry of bot kinds. A kind missing here is unknown: its bot never takes conversations (fail
// closed to the inbox's team).
var BotKinds = map[string]BotKindSpec{
	BotKindPerson: {},
	BotKindAI:     {Worker: true},
	BotKindScript: {Worker: true},
	BotKindTeam:   {},
}

// WorkerBotKind reports whether kind is a known kind whose replies the bot worker produces.
func WorkerBotKind(kind string) bool {
	spec, ok := BotKinds[kind]
	return ok && spec.Worker
}

// Agent is a tenant-scoped actor that can be assigned conversations. MemberID (the member's user ID) is set for a
// human agent, BotID for a bot agent.
type Agent struct {
	ID, TenantID, Type, MemberID, BotID string
	// Kind is the bot kind (BotKinds); a human agent is a person.
	Kind                 string
	Status, ReviewPolicy string
	CreatedAt, UpdatedAt time.Time
}

// Team is a named group of agents; AgentIDs are its members, ordered by ID.
type Team struct {
	ID, TenantID, Name string
	Default            bool
	// AgentIDs are the members' human agent IDs (kept until EPIC-013 R7); MemberIDs are the members' user IDs
	// (EPIC-013 R2). Both are ordered by ID and name the same people.
	AgentIDs, MemberIDs  []string
	CreatedAt, UpdatedAt time.Time
}

// Inbox groups channel connections under one routing rule: FirstAgentID (empty when none) takes new conversations,
// otherwise they go to FallbackTeamID's queue. ConnectionIDs are ordered by ID. InactivityMinutes is how long an open
// turn of the inbox may stay inactive before it closes (P7b, owner decision Q7).
type Inbox struct {
	ID, TenantID, Name           string
	Default                      bool
	FirstAgentID, FallbackTeamID string
	InactivityMinutes            int
	ConnectionIDs                []string
	CreatedAt, UpdatedAt         time.Time
}

// Multiple bots (agent conversation migration P7b, owner decision Q4): a tenant has many bots; each inbox names the
// bot that replies on its channels (its first agent). A bot's agent carries whether it is enabled and whether its
// replies wait for review, for every inbox it serves.
const (
	// InboxInactivityDefault, Min and Max bound an inbox's turn inactivity window in minutes (24 h, 1 h, 7 days).
	InboxInactivityDefault = 1440
	InboxInactivityMin     = 60
	InboxInactivityMax     = 10080
	// BotListLimit bounds a tenant's bots; each bot is configured by the owner.
	BotListLimit = 50
)

// Bot is one bot with its agent's state and the inboxes it serves.
type Bot struct {
	ID, TenantID, Name, Brain string
	// Kind is the bot agent's kind (BotKinds); it equals Brain.
	Kind string
	// TeamID is the team of a team bot (empty otherwise).
	TeamID                  string
	Default                 bool
	AgentID                 string
	Enabled, ReviewRequired bool
	// AutoSendAnswers and AutoSendWrittenAnswers are an AI bot's opt-ins to sending eligible AI answers itself
	// (channel routing plan B1); they apply only while the bot is enabled without review.
	AutoSendAnswers, AutoSendWrittenAnswers bool
	// Stats is the readiness of this bot's own AI answers (staff reviews in the window) and the tenant's automatic
	// AI answers of the last 24 hours (the daily cap is per tenant).
	Stats                AIAnswerStats
	InboxIDs             []string
	CreatedAt, UpdatedAt time.Time
}

// BotInput creates or replaces a bot's settings (the brain is fixed at creation). TeamID names the team of a team bot
// (required for brain team, refused otherwise).
type BotInput struct {
	Name, Brain, TeamID     string
	Enabled, ReviewRequired bool
	// AutoSendAnswers and AutoSendWrittenAnswers change the AI bot's opt-ins; nil keeps them. Both are cleared while
	// the bot is disabled or reviews every reply, and enabling one needs the bot's readiness (AIAnswerStats.Ready).
	AutoSendAnswers, AutoSendWrittenAnswers *bool
}

// TeamInput creates or replaces a team: its name and members (agent IDs of active members, at least one).
type TeamInput struct {
	Name string
	// MemberIDs (user IDs, EPIC-013 R2) or the older AgentIDs (human agent IDs) name the members; when both are given
	// they must name the same people. Validation fills both.
	MemberIDs, AgentIDs []string
}

// TeamMemberRef is a current member of the tenant with an active human agent: the pair a team writes to both
// team_members and team_agents.
type TeamMemberRef struct {
	MemberID, AgentID string
}

// TeamMemberLimit bounds a team's members.
const TeamMemberLimit = 500

// InboxInput creates or replaces an inbox's settings. FirstAgentID names the bot of any kind (an agent of the tenant)
// that takes new conversations; BotID is the older way to name a non-person bot by its bot ID. Both empty means no
// bot: conversations go straight to the fallback team (owner decision Q5).
type InboxInput struct {
	Name, BotID, FirstAgentID, FallbackTeamID string
	InactivityMinutes                         int
}

// InactivityWindow is the inbox's turn inactivity window; zero (unknown) is the 24 h default.
func InactivityWindow(minutes int) time.Duration {
	if minutes <= 0 {
		return TurnInactivityWindow
	}
	return time.Duration(minutes) * time.Minute
}

// BotAgentState is how the tenant reply mode is expressed on the default bot agent and default inbox.
type BotAgentState struct {
	Status, ReviewPolicy string
	// FirstOnInbox puts the bot agent first on the default inbox; otherwise conversations go to the fallback team.
	FirstOnInbox bool
}

// BotAgentStateFor maps a reply mode to the default bot agent: off (or never saved) disables it and takes it off the
// inbox; suggest keeps it first with every reply reviewed; auto_send keeps it first without review. The
// auto_send_answers opt-in stays a reply setting. The backfill migration applies the same mapping.
func BotAgentStateFor(mode string) BotAgentState {
	switch mode {
	case ReplyModeSuggest:
		return BotAgentState{Status: AgentStatusActive, ReviewPolicy: ReviewPolicyRequired, FirstOnInbox: true}
	case ReplyModeAutoSend:
		return BotAgentState{Status: AgentStatusActive, ReviewPolicy: ReviewPolicyNone, FirstOnInbox: true}
	default:
		return BotAgentState{Status: AgentStatusDisabled, ReviewPolicy: ReviewPolicyRequired}
	}
}

// Agent actions (agent conversation migration P5): one contract for every agent, guarded by the turn version.

// TurnVersionConflictCode is the error code of an agent action whose expected_turn_version is not the turn's current
// version; the error data is the current turn.
const TurnVersionConflictCode = "TURN_VERSION_CONFLICT"

// TurnTransferInput moves a turn to exactly one of an agent (ToAgentID) or a team queue (ToTeamID, with Reason).
type TurnTransferInput struct {
	ExpectedVersion     int64
	ToAgentID, ToTeamID string
	// Reason is the handoff reason of a team transfer; empty means staff_handoff.
	Reason string
}

// TurnSendInput sends a channel reply as the turn's assignee; ClientMessageID makes it idempotent.
type TurnSendInput struct {
	ExpectedVersion int64
	ClientMessageID string
	Text            string
	Attachments     []string
}

// TurnAssignment is the agent-model assignment of a turn, derived from its legacy control fields (agent conversation
// migration P3: dual write, nothing reads it yet). The repository resolves each part to a row ID inside the tenant;
// a part that does not resolve is stored as NULL and reported by the consistency checker.
type TurnAssignment struct {
	// BotAgent assigns the turn to its inbox's bot agent, else the tenant's default bot agent (P7b).
	BotAgent bool
	// MemberID assigns the turn to that member's human agent.
	MemberID *string
	// SalesTeam puts the turn in the default Sales team (its queue when no agent is assigned).
	SalesTeam bool
}

// TurnAssignmentFor maps a turn's legacy fields to its agent-model assignment. An open BOT_ACTIVE turn belongs to the
// bot agent with no team; an open turn held by a member (control sales + assignee) belongs to that member's agent in
// the Sales team; every other open turn (waiting for staff, or an UNKNOWN combination) waits unassigned in the Sales
// team queue. A closed turn keeps its last handler's agent (assignee, else last_handler_id) and no team. The backfill
// migration and the checker (repository.TurnAssignmentRepository) apply the same mapping in SQL.
func TurnAssignmentFor(t MessagingTurn) TurnAssignment {
	if t.Lifecycle == TurnClosed {
		handler := t.AssigneeID
		if handler == nil {
			handler = t.LastHandlerID
		}
		return TurnAssignment{MemberID: handler}
	}
	switch {
	case t.HandlingState() == "BOT_ACTIVE":
		return TurnAssignment{BotAgent: true}
	case t.Control == "sales" && t.AssigneeID != nil:
		return TurnAssignment{MemberID: t.AssigneeID, SalesTeam: true}
	default:
		return TurnAssignment{SalesTeam: true}
	}
}

// TurnAssignmentReport is the read-only consistency check of the dual-written turn assignment
// (cmd/turn-assignment-check). Mismatched turns store an agent-model assignment that differs from the one derived
// from their legacy fields; unresolved turns need an agent, team or inbox that does not exist (e.g. an assignee
// without a human agent). ByState keys are BOT_ACTIVE, WAITING_STAFF, STAFF_ACTIVE, UNKNOWN (open turns) and closed.
type TurnAssignmentReport struct {
	Tenant     string                          `json:"tenant,omitempty"`
	Turns      int64                           `json:"turns"`
	Mismatched int64                           `json:"mismatched"`
	Unresolved int64                           `json:"unresolved"`
	ByState    map[string]TurnAssignmentCounts `json:"by_state"`
	Samples    []TurnAssignmentSample          `json:"samples"`
}

// TurnAssignmentCounts counts turns in one handling state and which assignment fields disagree.
type TurnAssignmentCounts struct {
	Turns         int64 `json:"turns"`
	Mismatched    int64 `json:"mismatched"`
	AgentMismatch int64 `json:"assignee_agent_mismatch"`
	TeamMismatch  int64 `json:"team_mismatch"`
	InboxMismatch int64 `json:"inbox_mismatch"`
	Unresolved    int64 `json:"unresolved"`
}

// TurnAssignmentSample names one mismatched or unresolved turn by ID only.
type TurnAssignmentSample struct {
	TenantID      string `json:"tenant_id"`
	TurnID        string `json:"turn_id"`
	State         string `json:"state"`
	AgentMismatch bool   `json:"assignee_agent_mismatch"`
	TeamMismatch  bool   `json:"team_mismatch"`
	InboxMismatch bool   `json:"inbox_mismatch"`
	Unresolved    bool   `json:"unresolved"`
}

// InboxRouting is the routing rule that applies to one conversation thread (agent conversation migration P4): the
// inbox holding the thread's channel connection, else the tenant's default inbox (simulator threads, disconnected
// connections). New turns go to BotAgentID when the inbox's first agent is an active bot agent, otherwise to the
// FallbackTeamID queue (owner default Q5: an inbox without an active bot routes straight to its team). A tenant with no
// inbox resolves to the zero value: no bot, which fails closed to staff.
type InboxRouting struct {
	InboxID, FallbackTeamID string
	DefaultInbox            bool
	// BotAgentID is the inbox's first agent when it is an active bot agent of a known worker kind; empty when no bot
	// takes new turns (an unknown kind fails closed to the team).
	BotAgentID string
	// BotKind is that bot agent's kind (empty without a bot).
	BotKind string
	// PersonMemberID is the member new turns of the inbox are assigned to: the member of an active person first agent
	// (channel routing plan A2), or the chosen active member of a team bot's team. Empty otherwise.
	PersonMemberID string
	// ReviewPolicy is that bot agent's review policy (empty without a bot).
	ReviewPolicy string
	// AutoSendAnswers and AutoSendWrittenAnswers are that bot's AI answer opt-ins (false without a bot).
	AutoSendAnswers, AutoSendWrittenAnswers bool
	// InactivityMinutes is the inbox's turn inactivity window (0 without an inbox: the 24 h default).
	InactivityMinutes int
}

// Bot runtime decision modes and states (P8c/P8d).
const (
	BotDecisionShadow  = "shadow"
	BotDecisionAct     = "act"
	BotDecisionWaiting = "waiting"
	BotDecisionDone    = "done"
	// BotRouteAI is a shadow decision that the AI would be asked (shadow mode never calls the AI).
	BotRouteAI = "ai"
)

// BotDecision is one customer message event the bot worker handled. In act mode its ID is the AI run ID and the
// bot send request ID.
type BotDecision struct {
	ID, TenantID, EventID, TurnID, ThreadID, TriggerMessageID, BotAgentID string
	// RequestedBy is the member who asked the bot (ask-bot); empty for a customer message.
	RequestedBy                                           string
	Mode, Status, Route, ScriptVersionID, Outcome, Reason string
	TurnVersion, ControlGeneration, ContextRevision       int64
	Attempts                                              int
	AvailableAt, CreatedAt, UpdatedAt                     time.Time
}

// BotOn reports whether the bot takes conversations of this inbox (today's reply mode suggest or auto_send).
func (r InboxRouting) BotOn() bool { return r.BotAgentID != "" }

// AutoSend reports whether the bot may send its eligible replies without staff review (today's auto_send). Any
// review policy other than none keeps every reply waiting for review.
func (r InboxRouting) AutoSend() bool { return r.BotOn() && r.ReviewPolicy == ReviewPolicyNone }

// ReplyMode expresses the routing rule as the legacy tenant reply mode, the inverse of BotAgentStateFor for the
// default inbox (used by the reply-mode facade).
func (r InboxRouting) ReplyMode() string {
	switch {
	case !r.BotOn():
		return ReplyModeOff
	case r.AutoSend():
		return ReplyModeAutoSend
	default:
		return ReplyModeSuggest
	}
}

// ReplyModeFor maps an inbox's bot settings to the reply mode with the same behavior: bot off is off whatever the
// review choice; bot on is suggest with review, auto_send without.
func ReplyModeFor(botEnabled, reviewRequired bool) string {
	switch {
	case !botEnabled:
		return ReplyModeOff
	case reviewRequired:
		return ReplyModeSuggest
	default:
		return ReplyModeAutoSend
	}
}

// InboxSettings is an inbox with the routing rule its bot agent gives it.
type InboxSettings struct {
	Inbox   Inbox
	Routing InboxRouting
}

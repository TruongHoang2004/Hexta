package types

import "time"

// Agent model (agent-based conversation migration P2, EPIC-013 R3). A connection routes new threads to one agent: a
// bot agent (one AI bot, with a fallback team) or a team agent (one team). Human agent rows (one per member) remain
// until EPIC-013 R7 for the turn assignment and team_agents.
const (
	AgentTypeHuman = "human"
	AgentTypeBot   = "bot"
	// AgentTypeTeam is a team agent (EPIC-013 R3): it stands for one team and has neither member nor bot.
	AgentTypeTeam = "team"

	AgentStatusActive   = "active"
	AgentStatusDisabled = "disabled"

	// ReviewPolicyRequired: the agent's replies wait for staff review (today's suggest mode).
	ReviewPolicyRequired = "required"
	ReviewPolicyNone     = "none"

	// BotBrainAI is the only bot brain since EPIC-013 R3 (D9: script and team bots are removed).
	BotBrainAI = "ai"

	// DefaultTeamName and DefaultBotName name the team and the disabled AI bot every tenant gets (E10).
	DefaultTeamName = "Sales"
	DefaultBotName  = "Bot"

	// Read bounds: agents grow with members (plus the routing agents); teams are a handful per tenant.
	AgentListLimit = 500
	TeamListLimit  = 100
	// RoutingAgentLimit bounds a tenant's bot and team agents; each is configured by the owner.
	RoutingAgentLimit = 100
)

// Agent kinds. A routing agent is kind ai (a bot agent; renamed bot in R7) or team; a human agent row is kind person.
// Script, team and person bots are gone (D9, EPIC-013 R3); stored script bot agents stay unroutable until R7.
const (
	// BotKindPerson is a human agent row (one per member, until R7).
	BotKindPerson = "person"
	// BotKindAI is a bot agent: its AI bot answers through the reply router and the AI runtime.
	BotKindAI = "ai"
	// AgentKindTeam is a team agent: a member of its team handles its conversations.
	AgentKindTeam = "team"
)

// Agent is a tenant-scoped actor that can be assigned conversations. MemberID (the member's user ID) is set for a
// human agent, BotID for a bot agent; a team agent has neither.
type Agent struct {
	ID, TenantID, Type, MemberID, BotID string
	// Kind is ai (bot agent), team (team agent) or person (human agent).
	Kind                 string
	Status, ReviewPolicy string
	// Name, TeamID (a team agent's team, a bot agent's fallback team), InactivityMinutes and Default describe a
	// routing agent (EPIC-013 R3). ConnectionIDs are the connections routed to it (listing only).
	Name, TeamID         string
	InactivityMinutes    int
	Default              bool
	ConnectionIDs        []string
	CreatedAt, UpdatedAt time.Time
}

// RoutingAgent reports whether the agent can be a connection's agent: a bot agent of an AI bot or a team agent.
func (a Agent) RoutingAgent() bool {
	return (a.Type == AgentTypeBot && a.Kind == BotKindAI) || a.Type == AgentTypeTeam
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

// Session inactivity window of an agent in minutes (E5; formerly per inbox): 24 h by default, 1 h to 7 days.
const (
	InactivityDefault = 1440
	InactivityMin     = 60
	InactivityMax     = 10080
)

// Bot is one AI bot with its agent's state.
type Bot struct {
	ID, TenantID, Name, Brain string
	// Kind is the bot agent's kind (ai).
	Kind string
	// TeamID is a legacy team bot's team (empty for AI bots; the column goes in R7).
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
	CreatedAt, UpdatedAt time.Time
}

// BotInput replaces an AI bot's settings (PUT /bots/:id): name, enabled, review and the AI answer opt-ins. Agent
// settings (AgentInput) change the same name, enabled and review fields on the bot agent.
type BotInput struct {
	Name                    string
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

// AgentInput creates or changes a routing agent (EPIC-013 R3). Kind (ai or team) is fixed at creation; a bot agent
// is created together with its AI bot. TeamID is the team (team agent) or fallback team (bot agent). Enabled and
// ReviewRequired apply to a bot agent only. Default true makes the agent the tenant's default agent (new connections
// and simulator threads); the flag moves from the previous default, it cannot be cleared directly.
type AgentInput struct {
	Kind, Name, TeamID      string
	Enabled, ReviewRequired bool
	InactivityMinutes       int
	Default                 bool
}

// ConnectionAgentInput points a channel connection at a routing agent.
type ConnectionAgentInput struct {
	AgentID string
}

// InactivityWindow is an agent's session inactivity window; zero (unknown) is the 24 h default.
func InactivityWindow(minutes int) time.Duration {
	if minutes <= 0 {
		return TurnInactivityWindow
	}
	return time.Duration(minutes) * time.Minute
}

// Agent actions (agent conversation migration P5): one contract for every agent, guarded by the turn version.

// TurnVersionConflictCode is the error code of an agent action whose expected_turn_version is not the turn's current
// version; the error data is the current turn.
const TurnVersionConflictCode = "TURN_VERSION_CONFLICT"

// TurnTransferInput moves a turn to exactly one of an agent (ToAgentID: a member's human agent or the conversation's
// bot agent) or the team queue of the conversation's agent (ToTeamID, with Reason).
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
	// BotAgent assigns the turn to its thread's bot agent, else the tenant's default bot agent (EPIC-013 R3).
	BotAgent bool
	// MemberID assigns the turn to that member's human agent.
	MemberID *string
	// SalesTeam puts the turn in the team of its thread's agent (its queue when no agent is assigned; the name is kept
	// from when it was always the default Sales team).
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

// AgentRouting is the routing rule of one conversation thread (EPIC-013 R3, replacing the inbox): the agent of the
// thread's connection (connection_agents), else the tenant's default agent (simulator threads, connections without a
// row). New turns go to BotAgentID when that agent is an active bot agent; otherwise they wait in TeamID's queue (a
// team agent, or a disabled bot agent's fallback team). A tenant with no default agent resolves to the zero value: no
// bot, which fails closed to staff.
type AgentRouting struct {
	// AgentID, AgentType and TeamID describe the thread's agent; Default marks the tenant's default agent.
	AgentID, AgentType, TeamID string
	Default                    bool
	// BotAgentID is the agent when it is an active bot agent; empty when no bot takes new turns.
	BotAgentID string
	// BotKind is that bot agent's kind (ai; empty without a bot).
	BotKind string
	// ReviewPolicy is that bot agent's review policy (empty without a bot).
	ReviewPolicy string
	// AutoSendAnswers and AutoSendWrittenAnswers are that bot's AI answer opt-ins (false without a bot).
	AutoSendAnswers, AutoSendWrittenAnswers bool
	// InactivityMinutes is the agent's session inactivity window (0 without an agent: the 24 h default).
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

// BotOn reports whether the thread's agent is an active bot agent (the former reply modes suggest and auto_send).
func (r AgentRouting) BotOn() bool { return r.BotAgentID != "" }

// AutoSend reports whether the bot may send its eligible replies without staff review (today's auto_send). Any
// review policy other than none keeps every reply waiting for review.
func (r AgentRouting) AutoSend() bool { return r.BotOn() && r.ReviewPolicy == ReviewPolicyNone }

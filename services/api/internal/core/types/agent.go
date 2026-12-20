package types

import "time"

// Agent model (EPIC-013, design section 3). A connection routes its conversations to exactly one agent (D2): a bot
// agent (one AI bot, with a fallback team behind it) or a team agent (one team). A team is not an agent (D4); its
// members are tenant members (team_members).
const (
	// AgentKindBot is a bot agent: its AI bot answers through the reply router and the AI runtime.
	AgentKindBot = "bot"
	// AgentKindTeam is a team agent: a member of its team handles its conversations.
	AgentKindTeam = "team"

	AgentStatusActive   = "active"
	AgentStatusDisabled = "disabled"

	// ReviewPolicyRequired: the bot agent's replies wait for staff review.
	ReviewPolicyRequired = "required"
	ReviewPolicyNone     = "none"

	// DefaultTeamName and DefaultBotName name the team and the disabled AI bot every tenant gets (E10).
	DefaultTeamName = "Sales"
	DefaultBotName  = "Bot"

	// Read bounds: each agent is configured by the owner; teams are a handful per tenant.
	AgentListLimit = 100
	TeamListLimit  = 100
	// RoutingAgentLimit bounds a tenant's agents.
	RoutingAgentLimit = 100
)

// Agent is the responder a connection is routed to. BotID is set for a bot agent only.
type Agent struct {
	ID, TenantID string
	// Kind is AgentKindBot or AgentKindTeam; it is fixed at creation.
	Kind, BotID          string
	Status, ReviewPolicy string
	// Name is shown in settings and on the desk. TeamID is the team (team agent) or the fallback team (bot agent, E1).
	// InactivityMinutes is the inactivity window of its sessions (E5). Default marks the tenant's default agent (new
	// connections and simulator threads). ConnectionIDs are the connections routed to it (listing only).
	Name, TeamID         string
	InactivityMinutes    int
	Default              bool
	ConnectionIDs        []string
	CreatedAt, UpdatedAt time.Time
}

// Team is a named group of tenant members; MemberIDs are their user IDs, ordered.
type Team struct {
	ID, TenantID, Name   string
	Default              bool
	MemberIDs            []string
	CreatedAt, UpdatedAt time.Time
}

// Session inactivity window of an agent in minutes (E5): 24 h by default, 1 h to 7 days.
const (
	InactivityDefault = 1440
	InactivityMin     = 60
	InactivityMax     = 10080
)

// Bot is one AI bot with its agent's state.
type Bot struct {
	ID, TenantID, Name      string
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

// TeamInput creates or replaces a team: its name and members (user IDs of current tenant members, at least one).
type TeamInput struct {
	Name      string
	MemberIDs []string
}

// TeamMemberLimit bounds a team's members.
const TeamMemberLimit = 500

// AgentInput creates or changes an agent. Kind (bot or team) is fixed at creation; a bot agent is created together
// with its AI bot. TeamID is the team (team agent) or fallback team (bot agent). Enabled and ReviewRequired apply to a
// bot agent only. Default true makes the agent the tenant's default agent; the flag moves from the previous default,
// it cannot be cleared directly.
type AgentInput struct {
	Kind, Name, TeamID      string
	Enabled, ReviewRequired bool
	InactivityMinutes       int
	Default                 bool
}

// ConnectionAgentInput points a channel connection at an agent.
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

// Actions (design sections 4.5 and 6.1). A session action (send, transfer, close, draft approve and reject, ask-bot,
// bot send and bot transfer) names the session version its caller saw; a thread action (claim, assign, return to bot)
// names the thread version.
const (
	// TurnVersionConflictCode is the error code of a session action whose expected_turn_version is not the session's
	// current version; the error data is the current session.
	TurnVersionConflictCode = "TURN_VERSION_CONFLICT"
	// ThreadVersionConflictCode is the error code of a thread action whose expected_thread_version is not the thread's
	// current version; the error data is the current conversation.
	ThreadVersionConflictCode = "THREAD_VERSION_CONFLICT"

	// TransferToTeam releases a member session to the agent's team (the thread waits).
	TransferToTeam = "team"
	// TransferToBot returns a member session's conversation to the thread agent's bot.
	TransferToBot = "bot"
)

// TurnTransferInput ends a member session by handing the conversation on: to the agent's team (To TransferToTeam,
// with Reason) or back to the bot (To TransferToBot).
type TurnTransferInput struct {
	ExpectedVersion int64
	To              string
	// Reason is the handover reason of a release to the team; empty means staff_handoff.
	Reason string
}

// TurnSendInput sends a channel reply as the session's handler; ClientMessageID makes it idempotent.
type TurnSendInput struct {
	ExpectedVersion int64
	ClientMessageID string
	Text            string
	Attachments     []string
}

// ThreadAssignInput is the owner's assignment of a thread to a member of its agent's team.
type ThreadAssignInput struct {
	ExpectedVersion int64
	MemberID        string
}

// AgentRouting is the routing rule of one agent, as a thread or a connection resolves it. A thread reads it through
// its own agent (thread.agent_id), so a change of the agent's team or state applies to its threads at once (D14). A
// tenant with no such agent resolves to the zero value: no bot, which fails closed to staff.
type AgentRouting struct {
	// AgentID, AgentKind, AgentName and TeamID describe the agent; Default marks the tenant's default agent.
	AgentID, AgentKind, AgentName, TeamID string
	Default                               bool
	// BotAgentID is the agent when it is an enabled bot agent; empty when no bot takes conversations (a team agent,
	// or a disabled bot agent).
	BotAgentID string
	// ReviewPolicy is that bot agent's review policy (empty without a bot).
	ReviewPolicy string
	// AutoSendAnswers and AutoSendWrittenAnswers are that bot's AI answer opt-ins (false without a bot).
	AutoSendAnswers, AutoSendWrittenAnswers bool
	// InactivityMinutes is the agent's session inactivity window (0 without an agent: the 24 h default).
	InactivityMinutes int
}

// BotOn reports whether the agent is an enabled bot agent.
func (r AgentRouting) BotOn() bool { return r.BotAgentID != "" }

// BotAgent reports whether the agent is a bot agent, enabled or not.
func (r AgentRouting) BotAgent() bool { return r.AgentKind == AgentKindBot }

// AutoSend reports whether the bot may send its eligible replies without staff review. Any review policy other than
// none keeps every reply waiting for review.
func (r AgentRouting) AutoSend() bool { return r.BotOn() && r.ReviewPolicy == ReviewPolicyNone }

// Bot runtime decision modes and states (P8c/P8d).
const (
	BotDecisionShadow  = "shadow"
	BotDecisionAct     = "act"
	BotDecisionWaiting = "waiting"
	BotDecisionDone    = "done"
	// BotRouteAI is a shadow decision that the AI would be asked (shadow mode never calls the AI).
	BotRouteAI = "ai"
)

// BotDecision is one customer message event the bot worker handled, or one member's ask-bot request. In act mode its
// ID is the AI run ID and the bot send request ID. TurnVersion and ContextRevision are the session's when the decision
// began; a session that moved on drops it.
type BotDecision struct {
	ID, TenantID, EventID, TurnID, ThreadID, TriggerMessageID, BotAgentID string
	// RequestedBy is the member who asked the bot (ask-bot); empty for a customer message.
	RequestedBy                                           string
	Mode, Status, Route, ScriptVersionID, Outcome, Reason string
	TurnVersion, ContextRevision                          int64
	Attempts                                              int
	AvailableAt, CreatedAt, UpdatedAt                     time.Time
}

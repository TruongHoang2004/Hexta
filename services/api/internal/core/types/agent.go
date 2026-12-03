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

	// DefaultTeamName and DefaultInboxName name the team and inbox every tenant gets.
	DefaultTeamName  = "Sales"
	DefaultInboxName = "Default"

	// Read bounds: agents grow with members (plus the bot); teams and inboxes are a handful per tenant.
	AgentListLimit = 500
	TeamListLimit  = 100
	InboxListLimit = 100
)

// Agent is a tenant-scoped actor that can be assigned conversations. MemberID (the member's user ID) is set for a
// human agent, BotID for a bot agent.
type Agent struct {
	ID, TenantID, Type, MemberID, BotID string
	Status, ReviewPolicy                string
	CreatedAt, UpdatedAt                time.Time
}

// Team is a named group of agents; AgentIDs are its members, ordered by ID.
type Team struct {
	ID, TenantID, Name   string
	Default              bool
	AgentIDs             []string
	CreatedAt, UpdatedAt time.Time
}

// Inbox groups channel connections under one routing rule: FirstAgentID (empty when none) takes new conversations,
// otherwise they go to FallbackTeamID's queue. ConnectionIDs are ordered by ID.
type Inbox struct {
	ID, TenantID, Name           string
	Default                      bool
	FirstAgentID, FallbackTeamID string
	ConnectionIDs                []string
	CreatedAt, UpdatedAt         time.Time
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

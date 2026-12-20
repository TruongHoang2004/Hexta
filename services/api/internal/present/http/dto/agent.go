package dto

import "time"

// Agent is a tenant-scoped actor that can be assigned conversations. member_id (the member's user ID) is set for a
// human agent, bot_id for a bot agent. review_policy required means its replies wait for staff review.
type Agent struct {
	ID   string `json:"id"`
	Type string `json:"type" enums:"human,bot"`
	// Kind is how the agent produces replies: person (a member), ai, script.
	Kind         string    `json:"kind" enums:"person,ai,script,team"`
	MemberID     *string   `json:"member_id"`
	BotID        *string   `json:"bot_id"`
	Status       string    `json:"status" enums:"active,disabled"`
	ReviewPolicy string    `json:"review_policy" enums:"none,required"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// AgentsResponse lists the tenant's agents: bot agents first, then by creation time and id (at most 500).
type AgentsResponse struct {
	Items []Agent `json:"items"`
}

// Team is a named group of tenant members. member_ids are the members' user IDs, agent_ids their human agent IDs
// (kept until the agent rows go), each ordered. is_default marks the "Sales" team every member joins.
type Team struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	IsDefault bool      `json:"is_default"`
	MemberIDs []string  `json:"member_ids"`
	AgentIDs  []string  `json:"agent_ids"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TeamRequest creates or replaces a team: a name and its members (1–500 current members of the tenant), by user ID
// (member_ids) or by the older human agent ID (agent_ids). When both are given they must name the same members.
type TeamRequest struct {
	Name      string   `json:"name" validate:"required,max=320"`
	MemberIDs []string `json:"member_ids" validate:"required_without=AgentIDs,omitempty,min=1,max=500,dive,min=1,max=255"`
	AgentIDs  []string `json:"agent_ids" validate:"required_without=MemberIDs,omitempty,min=1,max=500,dive,uuid"`
}

// TeamsResponse lists the tenant's teams: the default first, then by name and id (at most 100).
type TeamsResponse struct {
	Items []Team `json:"items"`
}

// Inbox groups channel connections under one routing rule: first_agent_id (null when none) takes new
// conversations, otherwise they go to fallback_team_id's queue. connection_ids are ordered by id. is_default marks
// the inbox new connections join.
type Inbox struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	IsDefault      bool    `json:"is_default"`
	FirstAgentID   *string `json:"first_agent_id"`
	FallbackTeamID string  `json:"fallback_team_id"`
	// TurnInactivityMinutes is how long an open conversation of this inbox may stay inactive before it closes.
	TurnInactivityMinutes int       `json:"turn_inactivity_minutes"`
	ConnectionIDs         []string  `json:"connection_ids"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// InboxesResponse lists the tenant's inboxes: the default first, then by name and id (at most 100).
type InboxesResponse struct {
	Items []Inbox `json:"items"`
}

// InboxRequest creates or replaces an inbox's settings (agent conversation P7b). first_agent_id names the bot of any
// kind (an agent ID: person, ai, script) that takes the inbox's new conversations; bot_id is the older way to name a
// non-person bot by its bot ID (at most one of the two). Both empty: no bot, conversations go straight to
// fallback_team_id's queue.
// turn_inactivity_minutes (60–10080, default 1440 when 0 or omitted) closes an inactive open conversation.
type InboxRequest struct {
	Name                  string `json:"name" validate:"required,max=320"`
	BotID                 string `json:"bot_id" validate:"omitempty,uuid"`
	FirstAgentID          string `json:"first_agent_id" validate:"omitempty,uuid"`
	FallbackTeamID        string `json:"fallback_team_id" validate:"required,uuid"`
	TurnInactivityMinutes int    `json:"turn_inactivity_minutes" validate:"omitempty,min=60,max=10080"`
}

// Bot is one bot of the tenant: enabled and review_required are its agent's state, shared by every inbox in
// inbox_ids (the inboxes whose bot it is).
type Bot struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Brain string `json:"brain" enums:"ai,script,team"`
	// Kind is the bot's kind (person, ai, script, team); a bot that is not a person has kind = brain.
	Kind string `json:"kind" enums:"person,ai,script,team"`
	// TeamID is the team of a team bot.
	TeamID         *string `json:"team_id"`
	IsDefault      bool    `json:"is_default"`
	AgentID        string  `json:"agent_id"`
	Enabled        bool    `json:"enabled"`
	ReviewRequired bool    `json:"review_required"`
	// AutoSendAnswers and AutoSendWrittenAnswers are an AI bot's opt-ins to sending templated price answers and its
	// own written answers itself; they apply only while the bot is enabled without review.
	AutoSendAnswers        bool `json:"auto_send_answers"`
	AutoSendWrittenAnswers bool `json:"auto_send_written_answers"`
	// AIAnswers is this bot's readiness: staff review of its own AI answers against the bar an opt-in requires
	// (auto_sent_24h counts the tenant's automatic answers: the daily limit is per tenant).
	AIAnswers AIAnswerReadiness `json:"ai_answers"`
	InboxIDs  []string          `json:"inbox_ids"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// BotsResponse lists the tenant's bots, default first.
type BotsResponse struct {
	Items []Bot `json:"items"`
}

// CreateBotRequest adds a bot; it replies nowhere until an inbox names it.
type CreateBotRequest struct {
	Name  string `json:"name" validate:"required,max=320"`
	Brain string `json:"brain" validate:"required,oneof=ai script team" enums:"ai,script,team"`
	// TeamID is the team of a team bot (required for brain team, refused otherwise).
	TeamID         string `json:"team_id" validate:"omitempty,uuid"`
	Enabled        *bool  `json:"enabled" validate:"required"`
	ReviewRequired *bool  `json:"review_required" validate:"required"`
}

// UpdateBotRequest replaces a bot's name and state (all fields required except team_id: a team bot may name another
// team; omitted keeps its team).
type UpdateBotRequest struct {
	Name           string `json:"name" validate:"required,max=320"`
	TeamID         string `json:"team_id" validate:"omitempty,uuid"`
	Enabled        *bool  `json:"enabled" validate:"required"`
	ReviewRequired *bool  `json:"review_required" validate:"required"`
	// AutoSendAnswers and AutoSendWrittenAnswers change an AI bot's opt-ins (omit to keep them). true needs an AI bot
	// enabled without review (400) whose own reviewed answers meet the bar (409); disabling the bot or requiring
	// review clears both.
	AutoSendAnswers        *bool `json:"auto_send_answers,omitempty"`
	AutoSendWrittenAnswers *bool `json:"auto_send_written_answers,omitempty"`
}

// InboxSettingsResponse is an inbox with its routing rule: bot_enabled reports that its first agent is an active bot
// agent, review_required that the bot's replies wait for staff review (always true while the bot is off). Both are
// derived for the default inbox only (the reply mode); read a non-default inbox's bot from the bot list.
type InboxSettingsResponse struct {
	Inbox          Inbox `json:"inbox"`
	BotEnabled     bool  `json:"bot_enabled"`
	ReviewRequired bool  `json:"review_required"`
}

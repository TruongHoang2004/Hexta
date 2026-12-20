package dto

import "time"

// Agent is a tenant-scoped actor that can be assigned conversations. A routing agent is a bot agent (type bot, kind
// ai: bot_id names its AI bot) or a team agent (type team, kind team); connections route new conversations to one
// (connection_ids). A human agent (type human, kind person, member_id set) is a member's row, kept until the agent
// rows are contracted. review_policy required means a bot agent's replies wait for staff review. team_id is a team
// agent's team or a bot agent's fallback team; session_inactivity_minutes closes its inactive sessions; is_default
// marks the agent of new connections and simulator conversations.
type Agent struct {
	ID   string `json:"id"`
	Type string `json:"type" enums:"human,bot,team"`
	// Kind is ai (bot agent), team (team agent) or person (human agent); legacy script bot agents read script.
	Kind                     string    `json:"kind" enums:"person,ai,script,team"`
	Name                     string    `json:"name"`
	MemberID                 *string   `json:"member_id"`
	BotID                    *string   `json:"bot_id"`
	TeamID                   string    `json:"team_id"`
	Status                   string    `json:"status" enums:"active,disabled"`
	ReviewPolicy             string    `json:"review_policy" enums:"none,required"`
	SessionInactivityMinutes int       `json:"session_inactivity_minutes"`
	IsDefault                bool      `json:"is_default"`
	ConnectionIDs            []string  `json:"connection_ids"`
	CreatedAt                time.Time `json:"created_at"`
	UpdatedAt                time.Time `json:"updated_at"`
}

// CreateAgentRequest adds a routing agent: kind ai creates a bot agent with its AI bot, kind team a team agent of
// team_id. enabled and review_required apply to a bot agent (a new bot agent starts as given). is_default true makes it
// the default agent. session_inactivity_minutes is 60–10080 (default 1440 when 0 or omitted).
type CreateAgentRequest struct {
	Kind                     string `json:"kind" validate:"required,oneof=ai team" enums:"ai,team"`
	Name                     string `json:"name" validate:"required,max=320"`
	TeamID                   string `json:"team_id" validate:"required,uuid"`
	Enabled                  bool   `json:"enabled"`
	ReviewRequired           bool   `json:"review_required"`
	SessionInactivityMinutes int    `json:"session_inactivity_minutes" validate:"omitempty,min=60,max=10080"`
	IsDefault                bool   `json:"is_default"`
}

// UpdateAgentRequest replaces a routing agent's settings (its kind is fixed). enabled and review_required apply to a
// bot agent. is_default true makes it the default agent; the current default cannot be set false (make another agent
// the default instead).
type UpdateAgentRequest struct {
	Name                     string `json:"name" validate:"required,max=320"`
	TeamID                   string `json:"team_id" validate:"required,uuid"`
	Enabled                  bool   `json:"enabled"`
	ReviewRequired           bool   `json:"review_required"`
	SessionInactivityMinutes int    `json:"session_inactivity_minutes" validate:"omitempty,min=60,max=10080"`
	IsDefault                bool   `json:"is_default"`
}

// ConnectionAgentRequest points a channel connection at a routing agent (a bot or team agent of the tenant).
type ConnectionAgentRequest struct {
	AgentID string `json:"agent_id" validate:"required,uuid"`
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

// Bot is one AI bot of the tenant: enabled and review_required are its bot agent's state.
type Bot struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Brain string `json:"brain" enums:"ai"`
	// Kind is the bot agent's kind (ai).
	Kind string `json:"kind" enums:"ai"`
	// TeamID is always null for an AI bot (the field goes with the legacy team bots).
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
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

// BotsResponse lists the tenant's bots, default first.
type BotsResponse struct {
	Items []Bot `json:"items"`
}

// UpdateBotRequest replaces an AI bot's name and state (the bot agent's settings change the same fields).
type UpdateBotRequest struct {
	Name           string `json:"name" validate:"required,max=320"`
	Enabled        *bool  `json:"enabled" validate:"required"`
	ReviewRequired *bool  `json:"review_required" validate:"required"`
	// AutoSendAnswers and AutoSendWrittenAnswers change the bot's opt-ins (omit to keep them). true needs the bot
	// enabled without review (400); disabling the bot or requiring review clears both.
	AutoSendAnswers        *bool `json:"auto_send_answers,omitempty"`
	AutoSendWrittenAnswers *bool `json:"auto_send_written_answers,omitempty"`
}

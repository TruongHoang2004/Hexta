// Package agentmodel holds the GORM rows of the agent model: bots, agents, teams, team members and connection agents
// (inboxes are no longer read since EPIC-013 R3; R7 drops them).
package agentmodel

import "time"

type Bot struct {
	ID        string
	TenantID  string
	Brain     string
	IsDefault bool
	Settings  string `gorm:"type:jsonb"`
	Name      string
	TeamID    *string
	// AgentID is the conversation agent of this bot, set when the agent is created.
	AgentID *string
	// AI answer opt-ins (an AI bot only); a new bot starts without them.
	AutoSendAnswers        bool
	AutoSendWrittenAnswers bool
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

func (Bot) TableName() string { return "bots" }

type Agent struct {
	ID           string
	TenantID     string
	Type         string
	MemberID     *string
	BotID        *string
	Kind         string
	Status       string
	ReviewPolicy string
	// Routing agent fields (EPIC-013 R3).
	Name                     string
	TeamID                   string
	SessionInactivityMinutes int
	IsDefault                bool
	CreatedAt                time.Time
	UpdatedAt                time.Time
}

func (Agent) TableName() string { return "agents" }

type Team struct {
	ID        string
	TenantID  string
	Name      string
	IsDefault bool
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (Team) TableName() string { return "teams" }

type TeamAgent struct {
	TenantID  string
	TeamID    string
	AgentID   string
	CreatedAt time.Time
}

func (TeamAgent) TableName() string { return "team_agents" }

// TeamMember is one tenant member (by user ID) in a team (EPIC-013 R2).
type TeamMember struct {
	TenantID  string
	TeamID    string
	MemberID  string
	CreatedAt time.Time
}

func (TeamMember) TableName() string { return "team_members" }

// ConnectionAgent is the agent a channel connection routes new threads to (EPIC-013 R3).
type ConnectionAgent struct {
	ConnectionID string
	TenantID     string
	AgentID      string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (ConnectionAgent) TableName() string { return "connection_agents" }

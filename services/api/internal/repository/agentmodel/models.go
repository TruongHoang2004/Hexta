// Package agentmodel holds the GORM rows of the agent model: AI bots, agents (bot and team), teams, team members and
// connection agents.
package agentmodel

import "time"

type Bot struct {
	ID        string
	TenantID  string
	IsDefault bool
	Settings  string `gorm:"type:jsonb"`
	Name      string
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
	ID                       string
	TenantID                 string
	BotID                    *string
	Kind                     string
	Status                   string
	ReviewPolicy             string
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

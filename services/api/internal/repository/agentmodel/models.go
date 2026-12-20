// Package agentmodel holds the GORM rows of the agent model foundation: bots, agents, teams and inboxes.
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
	CreatedAt    time.Time
	UpdatedAt    time.Time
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

type Inbox struct {
	ID                    string
	TenantID              string
	Name                  string
	IsDefault             bool
	FirstAgentID          *string
	FallbackTeamID        string
	TurnInactivityMinutes int
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

func (Inbox) TableName() string { return "inboxes" }

type InboxConnection struct {
	TenantID     string
	InboxID      string
	ConnectionID string
	CreatedAt    time.Time
}

func (InboxConnection) TableName() string { return "inbox_connections" }

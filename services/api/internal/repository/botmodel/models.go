// Package botmodel holds the GORM rows of the bot runtime (agent conversation migration P8).
package botmodel

import "time"

type Decision struct {
	ID                string
	TenantID          string
	EventID           string
	TurnID            string
	ThreadID          string
	TriggerMessageID  string
	BotAgentID        string
	RequestedBy       *string
	Mode              string
	Status            string
	Route             *string
	ScriptVersionID   *string
	Outcome           *string
	Reason            *string
	TurnVersion       int64
	ControlGeneration int64
	ContextRevision   int64
	Attempts          int
	AvailableAt       time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

func (Decision) TableName() string { return "bot_runtime_decisions" }

// Package replymodel holds the GORM rows of tenant reply settings and bot reply proposals.
package replymodel

import "time"

type Settings struct {
	TenantID               string
	AutoSendAnswers        bool
	AutoSendWrittenAnswers bool
	Version                int64
	UpdatedBy              string
	UpdatedAt              time.Time
}

func (Settings) TableName() string { return "tenant_reply_settings" }

type Proposal struct {
	ID                string
	TenantID          string
	ThreadID          string
	TurnID            string
	TriggerMessageID  string
	ControlGeneration int64
	ContextRevision   int64
	Status            string
	Route             *string
	Source            *string
	ScriptVersionID   *string
	AIRunID           *string `gorm:"column:ai_run_id"`
	Text              *string
	Reason            *string
	RequestedBy       *string
	DecidedBy         *string
	SentMessageID     *string
	Edited            *bool
	// CitedSourceIDs is a JSON string array (jsonb).
	CitedSourceIDs string `gorm:"column:cited_source_ids"`
	DraftMessageID *string
	BotAgentID     *string
	// Token use of the AI run behind the proposal (tenant statistics); 0 for scripts and older rows.
	AIInputTokens       int64 `gorm:"column:ai_input_tokens"`
	AIOutputTokens      int64 `gorm:"column:ai_output_tokens"`
	AICachedInputTokens int64 `gorm:"column:ai_cached_input_tokens"`
	Version             int64
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

func (Proposal) TableName() string { return "messaging_reply_proposals" }

// ProposalLabel joins a proposal with its script source label for the Desk.
type ProposalLabel struct {
	Proposal
	ScriptName    *string
	ScriptVersion *int64
}

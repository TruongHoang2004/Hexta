// Package repository reads and writes the conversation context's own database (hexta_conversation).
package repository

import (
	"context"
	"errors"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/bots"
	"gorm.io/gorm"
)

// BotAgents keeps the conversation context's bot agents in step with the bot registry's bot.changed events: the
// agents.bot_id foreign key no longer exists, so the feed is what ties an agent to its bot.
type BotAgents struct{ db *gorm.DB }

func NewBotAgents(db *gorm.DB) *BotAgents { return &BotAgents{db} }

// Apply upserts the bot agent of one snapshot and reports whether it changed the row. The agent is created with the id
// the event announces (so the bot registry and this context agree on it) or a fresh one when the event has none. A
// snapshot whose version is not newer than the stored one is ignored, so replays and reordered events cannot roll a bot
// agent back.
func (s *BotAgents) Apply(ctx context.Context, event bots.BotChanged) (bool, error) {
	if err := event.Validate(); err != nil {
		return false, errors.New("invalid bot event")
	}
	status, policy := "disabled", "none"
	if event.Enabled {
		status = "active"
	}
	if event.ReviewRequired {
		policy = "required"
	}
	result := s.db.WithContext(ctx).Exec(`INSERT INTO agents (id, tenant_id, type, kind, bot_id, status, review_policy, created_at, updated_at, bot_source_version)
		VALUES (COALESCE(NULLIF(?, '')::uuid, gen_random_uuid()), ?, 'bot', ?, ?::uuid, ?, ?, clock_timestamp(), clock_timestamp(), ?)
		ON CONFLICT ON CONSTRAINT agents_tenant_bot_key DO UPDATE SET kind = excluded.kind, status = excluded.status,
			review_policy = excluded.review_policy, updated_at = clock_timestamp(), bot_source_version = excluded.bot_source_version
		WHERE agents.bot_source_version < excluded.bot_source_version`,
		event.AgentID, event.TenantID, event.Brain, event.BotID, status, policy, event.Version)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

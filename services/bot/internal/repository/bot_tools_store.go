// Package repository reads the bot runtime's own database (hexta_bot).
package repository

import (
	"context"
	"encoding/json"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/bot/internal/core/types"
	"gorm.io/gorm"
)

// ToolStore serves the live tool service from hexta_bot: the bot decision that owns an AI run, and the published
// playbook's policy for the bot behind an agent. It reads only the bot runtime's own tables.
type ToolStore struct{ db *gorm.DB }

func NewToolStore(db *gorm.DB) *ToolStore { return &ToolStore{db: db} }

func storeError(ctx context.Context) *apperrors.Error {
	return apperrors.ErrSystemError(ctx, "bot persistence operation failed")
}

// BotDecision returns the decision with the id in the tenant, or nil when there is none.
func (s *ToolStore) BotDecision(ctx context.Context, tenant, id string) (*types.BotDecision, *apperrors.Error) {
	var rows []struct {
		ID, TenantID, ThreadID, BotAgentID, Mode, Status string
	}
	if err := s.db.WithContext(ctx).Raw(`SELECT id::text AS id, tenant_id, thread_id::text AS thread_id, bot_agent_id::text AS bot_agent_id, mode, status
		FROM bot_runtime_decisions WHERE tenant_id = ? AND id::text = ?`, tenant, id).Scan(&rows).Error; err != nil {
		return nil, storeError(ctx)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	r := rows[0]
	return &types.BotDecision{ID: r.ID, TenantID: r.TenantID, ThreadID: r.ThreadID, BotAgentID: r.BotAgentID, Mode: r.Mode, Status: r.Status}, nil
}

// ToolPolicy returns what the published playbook of the bot behind the agent says about live tools, or nil when the
// bot has no published playbook (or no bot is known for the agent): then nothing is turned off.
func (s *ToolStore) ToolPolicy(ctx context.Context, tenant, botAgent string) (*types.ToolPolicy, *apperrors.Error) {
	var rows []struct{ Content []byte }
	if err := s.db.WithContext(ctx).Raw(`SELECT v.content FROM bots b
		JOIN bot_playbooks p ON p.tenant_id = b.tenant_id AND p.bot_id = b.id
		JOIN bot_playbook_versions v ON v.tenant_id = p.tenant_id AND v.bot_id = p.bot_id AND v.id = p.active_version_id
		WHERE b.tenant_id = ? AND b.agent_id::text = ?`, tenant, botAgent).Scan(&rows).Error; err != nil {
		return nil, storeError(ctx)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	var content struct {
		DisabledTools []string `json:"disabled_tools"`
		KnowledgeTags []string `json:"knowledge_tags"`
	}
	if err := json.Unmarshal(rows[0].Content, &content); err != nil {
		return nil, storeError(ctx)
	}
	return &types.ToolPolicy{DisabledTools: content.DisabledTools, KnowledgeTags: content.KnowledgeTags}, nil
}

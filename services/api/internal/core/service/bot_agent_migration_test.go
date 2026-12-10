package service

import (
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Bots created before bots.agent_id existed learn their agent from the conversation context when the migration runs.
func TestBotAgentBackfillMigration(t *testing.T) {
	db, apply := testutil.DatabaseBefore(t, "20261210090459")
	tenant, bot, agent := uuid.NewString(), uuid.NewString(), uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO bots (id, tenant_id, brain, is_default, settings, name, created_at, updated_at) VALUES (?, ?, 'ai', false, '{}', 'Bot', now(), now())`, bot, tenant).Error)
	require.NoError(t, db.Exec(`INSERT INTO agents (id, tenant_id, type, kind, bot_id, status, review_policy, created_at, updated_at) VALUES (?, ?, 'bot', 'ai', ?, 'active', 'none', now(), now())`, agent, tenant, bot).Error)

	apply()

	var got string
	require.NoError(t, db.Raw(`SELECT agent_id::text FROM bots WHERE id = ?`, bot).Scan(&got).Error)
	require.Equal(t, agent, got)
}

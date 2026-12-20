package service

import (
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Orders created from a conversation session before orders.messaging_thread_id existed learned their thread from that
// session when 20261210085000 ran; the EPIC-013 R4 reset (20261220143651) later deleted every conversation, so after
// the whole history both orders remain and neither keeps a link to a conversation that no longer exists.
func TestOrderThreadBackfillMigration(t *testing.T) {
	db, apply := testutil.DatabaseBefore(t, "20261210085000")
	tenant, thread, turn, linked, plain := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	require.NoError(t, db.Exec(`INSERT INTO messaging_threads (id, tenant_id, external_key, display_name, created_at, updated_at) VALUES (?, ?, ?, 'Khách', now(), now())`, thread, tenant, "key-"+thread).Error)
	require.NoError(t, db.Exec(`INSERT INTO messaging_turns (id, tenant_id, thread_id, lifecycle, control, context_revision, control_generation, version, last_activity_at)
		VALUES (?, ?, ?, 'open', 'system', 1, 1, 1, now())`, turn, tenant, thread).Error)
	for _, o := range []struct{ id, turn any }{{linked, turn}, {plain, nil}} {
		require.NoError(t, db.Exec(`INSERT INTO orders (id, tenant_id, order_number, status, payment_status, total_amount, source, delivery_address, messaging_turn_id, created_at, updated_at)
			VALUES (?, ?, ?, 'confirmed', 'paid', 100, 'web_form', 'x', ?, now(), now())`, o.id, tenant, "DH-"+uuid.NewString()[:6], o.turn).Error)
	}

	apply()

	var got []struct {
		ID           string
		Thread, Turn *string
	}
	require.NoError(t, db.Raw(`SELECT id, messaging_thread_id::text AS thread, messaging_turn_id::text AS turn FROM orders WHERE tenant_id = ? ORDER BY id`, tenant).Scan(&got).Error)
	require.Len(t, got, 2)
	for _, row := range got {
		require.Nil(t, row.Thread, row.ID)
		require.Nil(t, row.Turn, row.ID)
	}
	var threads int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM messaging_threads WHERE tenant_id = ?`, tenant).Scan(&threads).Error)
	require.Zero(t, threads)
}

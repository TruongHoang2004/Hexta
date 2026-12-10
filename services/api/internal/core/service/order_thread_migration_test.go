package service

import (
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Orders created from a conversation session before orders.messaging_thread_id existed learn their thread from that
// session when the migration runs; orders without a session stay without one.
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

	var got []struct{ ID, Thread *string }
	require.NoError(t, db.Raw(`SELECT id, messaging_thread_id::text AS thread FROM orders WHERE tenant_id = ? ORDER BY id`, tenant).Scan(&got).Error)
	threads := map[string]*string{}
	for _, row := range got {
		threads[*row.ID] = row.Thread
	}
	require.NotNil(t, threads[linked])
	require.Equal(t, thread, *threads[linked])
	require.Nil(t, threads[plain])
}

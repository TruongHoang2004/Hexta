package repository

import (
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/stretchr/testify/require"
)

const channelsMigration = "20261208021724"

func TestChannelBackfillCoversEveryConnection(t *testing.T) {
	db, applyRest := testutil.DatabaseBefore(t, channelsMigration)
	tenant := seedTenant(t, db, model.TenantStatusActive, "owner-a")
	live := seedConnection(t, db, tenant, types.ChannelStatusActive)
	// An older, disconnected binding of the same Page shares the channel.
	require.NoError(t, db.Exec(`INSERT INTO messaging_connections (id, tenant_id, version, platform, account_id, enabled, status, account_name, updated_at)
		SELECT gen_random_uuid(), tenant_id, 1, platform, account_id, false, 'disconnected', 'Old name', now() - interval '1 day' FROM messaging_connections WHERE id = ?`, live).Error)
	require.NoError(t, db.Exec(`UPDATE messaging_connections SET account_name = 'New name' WHERE id = ?`, live).Error)
	applyRest()
	want := events.ChannelID(tenant, "facebook", "page-"+live)
	require.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM channels WHERE tenant_id = ? AND id = ? AND account_name = 'New name'`, tenant, want))
	require.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM messaging_connections WHERE tenant_id = ? AND channel_id = ?`, tenant, want))
}

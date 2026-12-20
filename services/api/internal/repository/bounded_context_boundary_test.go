package repository

import (
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/stretchr/testify/require"
)

// boundedContextTables is the table ownership matrix of the DDD separation plan (section 3): every table of the API
// database belongs to exactly one bounded context, the unit that later becomes its own service and database. A new
// table must be assigned here, which forces the ownership decision at review time.
var boundedContextTables = map[string][]string{
	"core": {
		"identities",
		"sessions",
		"platform_operators",
		"tenants",
		"tenant_members",
		"tenant_invitations",
		"tenant_registration_requests",
		"channels",
		"channel_oauth_states",
		"customers",
		"products",
		"product_variants",
		"inventory_items",
		"stock_movements",
		"orders",
		"order_items",
		"order_cases",
		"order_case_lines",
		"order_case_events",
		"workflow_definitions",
		"workflow_versions",
		"workflow_steps",
		"work_items",
		"work_events",
		"audit_logs",
		"ai_drafts",
		"domain_events",
		"core_outbox",
	},
	"conversation": {
		"messaging_threads",
		"messaging_turns",
		"messaging_messages",
		"messaging_message_attachments",
		"messaging_uploads",
		"messaging_ingress",
		"messaging_ingress_quarantine",
		"messaging_reply_proposals",
		"messaging_conversation_views",
		"messaging_connections",
		"outbound_intents",
		"outbound_attempts",
		"inboxes",
		"inbox_connections",
		"agents",
		"teams",
		"team_agents",
		"conversation_outbox",
		// Tenant statistics rollup (EPIC-012): derived from the tables above and rebuilt by the stats worker.
		"stats_hourly",
		"stats_active_customers",
		"stats_rollup_state",
	},
	"bot": {
		"bots",
		"bot_playbooks",
		"bot_playbook_versions",
		"bot_configure_grants",
		"bot_test_cases",
		"bot_runtime_decisions",
		"scripts",
		"script_versions",
		"script_member_permissions",
		"knowledge_documents",
		"knowledge_sync_jobs",
		"reply_review_examples",
		"quick_replies",
		"tenant_ai_instructions",
		"tenant_reply_settings",
		"bot_outbox",
	},
	"publishing": {
		"publishing_groups",
		"publishing_group_channels",
		"publishing_group_members",
		"publishing_posts",
		"publishing_library_items",
		"publishing_library_media",
		"publishing_post_media",
		"publishing_uploads",
		"publishing_attempts",
		"publishing_reviews",
		"publishing_outbox",
	},
}

func contextOfTable() map[string]string {
	owner := map[string]string{}
	for context, tables := range boundedContextTables {
		for _, table := range tables {
			owner[table] = context
		}
	}
	return owner
}

// TestEveryTableHasOneBoundedContextAndNoForeignKeyCrossesOne keeps the physical split possible: a foreign key between
// two contexts would stop a context from moving to its own database, so the schema must never grow one. Cross-context
// references are plain IDs validated by services, ports or events.
func TestEveryTableHasOneBoundedContextAndNoForeignKeyCrossesOne(t *testing.T) {
	db := testutil.Database(t)
	owner := contextOfTable()

	var tables []string
	require.NoError(t, db.Raw(`SELECT tablename FROM pg_tables WHERE schemaname = 'public' ORDER BY 1`).Scan(&tables).Error)
	var unowned []string
	seen := map[string]bool{}
	for _, table := range tables {
		seen[table] = true
		if owner[table] == "" {
			unowned = append(unowned, table)
		}
	}
	require.Empty(t, unowned, "assign these tables to a bounded context in boundedContextTables")
	for table := range owner {
		require.True(t, seen[table], "boundedContextTables lists %s but the schema has no such table", table)
	}

	var keys []struct{ Child, Name, Parent string }
	require.NoError(t, db.Raw(`SELECT conrelid::regclass::text AS child, conname AS name, confrelid::regclass::text AS parent
		FROM pg_constraint WHERE contype = 'f' AND connamespace = 'public'::regnamespace ORDER BY 1, 2`).Scan(&keys).Error)
	require.NotEmpty(t, keys, "intra-context foreign keys are expected")
	for _, key := range keys {
		require.Equal(t, owner[key.Child], owner[key.Parent], "foreign key %s links %s (%s) to %s (%s) across bounded contexts", key.Name, key.Child, owner[key.Child], key.Parent, owner[key.Parent])
	}
}

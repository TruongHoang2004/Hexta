-- Modify "agents" table
ALTER TABLE "agents" DROP CONSTRAINT "agents_bot_fkey", DROP CONSTRAINT "agents_tenant_id_fkey";
-- Modify "bot_configure_grants" table
ALTER TABLE "bot_configure_grants" DROP CONSTRAINT "bot_configure_grants_member_fkey";
-- Modify "bot_runtime_decisions" table
ALTER TABLE "bot_runtime_decisions" DROP CONSTRAINT "bot_runtime_decisions_tenant_fkey";
-- Modify "bots" table
ALTER TABLE "bots" DROP CONSTRAINT "bots_team_fkey", DROP CONSTRAINT "bots_tenant_id_fkey";
-- Modify "inboxes" table
ALTER TABLE "inboxes" DROP CONSTRAINT "inboxes_tenant_id_fkey";
-- Modify "knowledge_documents" table
ALTER TABLE "knowledge_documents" DROP CONSTRAINT "knowledge_documents_tenant_id_fkey";
-- Modify "knowledge_sync_jobs" table
ALTER TABLE "knowledge_sync_jobs" DROP CONSTRAINT "knowledge_sync_jobs_tenant_id_fkey";
-- Modify "messaging_connections" table
ALTER TABLE "messaging_connections" DROP CONSTRAINT "messaging_connections_channel_fkey", DROP CONSTRAINT "messaging_connections_tenant_id_fkey";
-- Modify "messaging_conversation_views" table
ALTER TABLE "messaging_conversation_views" DROP CONSTRAINT "messaging_conversation_views_tenant_id_fkey";
-- Modify "messaging_reply_proposals" table
ALTER TABLE "messaging_reply_proposals" DROP CONSTRAINT "messaging_reply_proposals_script_fkey";
-- Modify "messaging_threads" table
ALTER TABLE "messaging_threads" DROP CONSTRAINT "messaging_threads_tenant_id_fkey";
-- Modify "orders" table
ALTER TABLE "orders" DROP CONSTRAINT "orders_messaging_turn_fkey";
-- Modify "publishing_group_channels" table
ALTER TABLE "publishing_group_channels" DROP CONSTRAINT "publishing_group_channels_channel_fkey";
-- Modify "publishing_groups" table
ALTER TABLE "publishing_groups" DROP CONSTRAINT "publishing_groups_tenant_id_fkey";
-- Modify "publishing_library_items" table
ALTER TABLE "publishing_library_items" DROP CONSTRAINT "publishing_library_items_channel_fkey", DROP CONSTRAINT "publishing_library_items_tenant_id_fkey";
-- Modify "publishing_posts" table
ALTER TABLE "publishing_posts" DROP CONSTRAINT "publishing_posts_channel_fkey", DROP CONSTRAINT "publishing_posts_tenant_id_fkey";
-- Modify "publishing_uploads" table
ALTER TABLE "publishing_uploads" DROP CONSTRAINT "publishing_uploads_tenant_id_fkey";
-- Modify "quick_replies" table
ALTER TABLE "quick_replies" DROP CONSTRAINT "quick_replies_tenant_id_fkey";
-- Modify "reply_review_examples" table
ALTER TABLE "reply_review_examples" DROP CONSTRAINT "reply_review_examples_tenant_id_fkey";
-- Modify "script_member_permissions" table
ALTER TABLE "script_member_permissions" DROP CONSTRAINT "script_member_permissions_member_fkey";
-- Modify "scripts" table
ALTER TABLE "scripts" DROP CONSTRAINT "scripts_tenant_id_fkey";
-- Modify "teams" table
ALTER TABLE "teams" DROP CONSTRAINT "teams_tenant_id_fkey";
-- Modify "tenant_ai_instructions" table
ALTER TABLE "tenant_ai_instructions" DROP CONSTRAINT "tenant_ai_instructions_tenant_id_fkey";
-- Modify "tenant_reply_settings" table
ALTER TABLE "tenant_reply_settings" DROP CONSTRAINT "tenant_reply_settings_tenant_id_fkey";

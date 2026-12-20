-- EPIC-013 R4 (plan section 4, W1): conversation data reset of the conversation service database, the counterpart of
-- migrations/api/20261220143651_r4_conversation_reset. Data only; the schema changes follow in the next migration.
-- This history is applied nowhere yet, so it only keeps the two databases' histories in step.
--
-- DESTRUCTIVE and not reversible: R4 deletes the conversation data instead of converting it (owner decision,
-- 2026-12-20). Connections, teams, team_members, bot and team agents and connection_agents stay. Every statement is a
-- no-op on an empty database.

-- 1. Conversation data, in one statement so the foreign keys between these tables hold.
TRUNCATE TABLE
  "messaging_conversation_views", "messaging_reply_proposals",
  "outbound_attempts", "outbound_intents", "messaging_message_attachments", "messaging_uploads",
  "messaging_messages", "messaging_turns", "messaging_threads",
  "messaging_ingress", "messaging_ingress_quarantine", "conversation_outbox",
  "stats_hourly", "stats_active_customers", "stats_rollup_state";

-- 2. Inboxes are dropped by the next migration; their rows go first because an inbox may name a human agent (step 4)
--    as its first agent.
DELETE FROM "inbox_connections";
DELETE FROM "inboxes";

-- 3. A connection routed to an agent that goes away falls back to the tenant's default agent (no row).
DELETE FROM "connection_agents" ca USING "agents" a
WHERE a."tenant_id" = ca."tenant_id" AND a."id" = ca."agent_id"
  AND NOT ((a."type" = 'bot' AND a."kind" = 'ai') OR (a."type" = 'team' AND a."kind" = 'team'));

-- 4. Bot agents (of AI bots) and team agents stay; human agent rows and the agents of script bots go, with their
--    team_agents links.
DELETE FROM "team_agents";
DELETE FROM "agents" WHERE NOT (("type" = 'bot' AND "kind" = 'ai') OR ("type" = 'team' AND "kind" = 'team'));

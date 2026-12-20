-- EPIC-013 R4 (plan section 4, W1): conversation data reset. Data only; the schema changes follow in
-- 20261220143724_r4_target_model.
--
-- DESTRUCTIVE and not reversible. Hexta has no production data (owner decision, 2026-12-20), so R4 deletes the
-- conversation data instead of converting it to the target model: every thread, session, message, attachment link,
-- staff upload record, ingress receipt, reply proposal, read-model row, outbound intent and attempt, queued conversation
-- event, bot runtime decision and statistics rollup row. Media objects stay in the media service (hexta_media) without
-- a reference from here.
--
-- Settings stay: tenants, members, connections, teams, team_members, bot and team agents, connection_agents, AI bots,
-- playbooks, test cases, scripts, knowledge, review examples. Every statement is a no-op on an empty database.

-- 1. Orders keep their rows but lose the link to a deleted conversation.
UPDATE "orders" SET "messaging_thread_id" = NULL, "messaging_turn_id" = NULL
WHERE "messaging_thread_id" IS NOT NULL OR "messaging_turn_id" IS NOT NULL;

-- 2. Conversation data, in one statement so the foreign keys between these tables hold.
TRUNCATE TABLE
  "messaging_conversation_views", "bot_runtime_decisions", "messaging_reply_proposals",
  "outbound_attempts", "outbound_intents", "messaging_message_attachments", "messaging_uploads",
  "messaging_messages", "messaging_turns", "messaging_threads",
  "messaging_ingress", "messaging_ingress_quarantine", "conversation_outbox",
  "stats_hourly", "stats_active_customers", "stats_rollup_state";

-- 3. Inboxes and the reply settings are dropped by the next migration; their rows go first because an inbox may name a
--    human agent (step 5) as its first agent.
DELETE FROM "inbox_connections";
DELETE FROM "inboxes";
DELETE FROM "tenant_reply_settings";

-- 4. A connection routed to an agent that goes away (never the case after the R3 conversion, which left script bot
--    agents unroutable) falls back to the tenant's default agent: a connection without a row resolves to it.
DELETE FROM "connection_agents" ca USING "agents" a
WHERE a."tenant_id" = ca."tenant_id" AND a."id" = ca."agent_id"
  AND NOT ((a."type" = 'bot' AND a."kind" = 'ai') OR (a."type" = 'team' AND a."kind" = 'team'));

-- 5. The target model has bot agents (of AI bots) and team agents only: the human agent row of every member and the
--    agents of script bots go, with their team_agents links (team_members names the members since R2).
DELETE FROM "team_agents";
DELETE FROM "agents" WHERE NOT (("type" = 'bot' AND "kind" = 'ai') OR ("type" = 'team' AND "kind" = 'team'));

-- 6. Script and team bots (D9). A team bot's agent became a team agent in R3 and stays; the playbook and test cases
--    of a removed bot go with it (ON DELETE CASCADE).
DELETE FROM "bots" WHERE "brain" <> 'ai';

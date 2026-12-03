-- Backfill drafts (agent conversation migration P6). Data only; the columns are new.
--
-- 1. author_agent_id of every outbound message, with the mapping the API writes on every insert (repository
--    messageAuthorSQL): the bot actor -> the tenant's default bot agent, a member -> that member's human agent. A
--    member without an agent stays NULL. Customer (inbound) messages have no author agent.
UPDATE "messaging_messages" m SET "author_agent_id" = COALESCE(
  CASE WHEN m."actor_id" = 'system:bot' THEN (SELECT a."id" FROM "agents" a JOIN "bots" b ON b."tenant_id" = a."tenant_id" AND b."id" = a."bot_id"
    WHERE a."tenant_id" = m."tenant_id" AND b."is_default") END,
  (SELECT a."id" FROM "agents" a WHERE a."tenant_id" = m."tenant_id" AND a."member_id" = m."actor_id"))
WHERE m."direction" = 'outbound' AND m."author_agent_id" IS NULL;

-- 2. Every pending proposal gets its pending draft once, as the router now writes for new work. The draft reuses the
--    proposal's ID (both are UUIDs from the same generator; a clash is skipped and stays without a draft) and keeps
--    its text, citations and time. Stale pending proposals (control changed) get a draft too: staleness is still
--    derived from the proposal's control generation, so they stay unsendable.
INSERT INTO "messaging_messages" ("id", "tenant_id", "thread_id", "turn_id", "direction", "actor_id", "body", "request_key",
  "request_hash", "status", "created_at", "content_type", "delivery_status", "author_agent_id", "draft_state", "cited_source_ids")
SELECT p."id", p."tenant_id", p."thread_id", p."turn_id", 'outbound', 'system:bot', p."text", p."id",
  encode(sha256(convert_to('draft:' || p."id"::text, 'UTF8')), 'hex'), 'draft', p."updated_at", 'text', 'received',
  (SELECT a."id" FROM "agents" a JOIN "bots" b ON b."tenant_id" = a."tenant_id" AND b."id" = a."bot_id"
    WHERE a."tenant_id" = p."tenant_id" AND b."is_default"),
  'pending', p."cited_source_ids"
FROM "messaging_reply_proposals" p
WHERE p."status" = 'pending' AND p."draft_message_id" IS NULL AND p."text" IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM "messaging_messages" x WHERE x."id" = p."id")
  AND NOT EXISTS (SELECT 1 FROM "messaging_messages" x WHERE x."tenant_id" = p."tenant_id" AND x."turn_id" = p."turn_id" AND x."draft_state" = 'pending');

UPDATE "messaging_reply_proposals" p SET "draft_message_id" = p."id"
WHERE p."status" = 'pending' AND p."draft_message_id" IS NULL
  AND EXISTS (SELECT 1 FROM "messaging_messages" m WHERE m."tenant_id" = p."tenant_id" AND m."id" = p."id" AND m."status" = 'draft');

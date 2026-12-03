-- Backfill the agent model foundation for every existing tenant (agent-based conversation migration P2). Data only:
-- the tables are new and empty, so each statement runs once over the current rows. The mapping matches the API sync
-- paths (types.BotAgentStateFor): reply mode off or never saved -> bot agent disabled (review required) and no
-- first agent on the inbox; suggest -> active, review required; auto_send -> active, no review. The tenant's
-- auto_send_answers opt-in stays in tenant_reply_settings.

-- One default bot (AI brain) per tenant.
INSERT INTO "bots" ("id", "tenant_id", "brain", "is_default", "settings", "created_at", "updated_at")
SELECT gen_random_uuid(), t."id", 'ai', true, '{}'::jsonb, now(), now()
FROM "tenants" t;

-- Its bot agent, routed by the current reply mode.
INSERT INTO "agents" ("id", "tenant_id", "type", "member_id", "bot_id", "status", "review_policy", "created_at", "updated_at")
SELECT gen_random_uuid(), b."tenant_id", 'bot', NULL, b."id",
       CASE WHEN s."reply_mode" IN ('suggest', 'auto_send') THEN 'active' ELSE 'disabled' END,
       CASE WHEN s."reply_mode" = 'auto_send' THEN 'none' ELSE 'required' END,
       now(), now()
FROM "bots" b
LEFT JOIN "tenant_reply_settings" s ON s."tenant_id" = b."tenant_id"
WHERE b."is_default";

-- One active human agent per current tenant member.
INSERT INTO "agents" ("id", "tenant_id", "type", "member_id", "bot_id", "status", "review_policy", "created_at", "updated_at")
SELECT gen_random_uuid(), m."tenant_id", 'human', m."user_id", NULL, 'active', 'none', now(), now()
FROM "tenant_members" m;

-- One default "Sales" team per tenant holding every human agent.
INSERT INTO "teams" ("id", "tenant_id", "name", "is_default", "created_at", "updated_at")
SELECT gen_random_uuid(), t."id", 'Sales', true, now(), now()
FROM "tenants" t;

INSERT INTO "team_agents" ("tenant_id", "team_id", "agent_id", "created_at")
SELECT a."tenant_id", tm."id", a."id", now()
FROM "agents" a
JOIN "teams" tm ON tm."tenant_id" = a."tenant_id" AND tm."is_default"
WHERE a."type" = 'human';

-- One default inbox per tenant: the bot agent first while it is active, the Sales team as fallback.
INSERT INTO "inboxes" ("id", "tenant_id", "name", "is_default", "first_agent_id", "fallback_team_id", "created_at", "updated_at")
SELECT gen_random_uuid(), t."id", 'Default', true,
       CASE WHEN a."status" = 'active' THEN a."id" END,
       tm."id", now(), now()
FROM "tenants" t
JOIN "teams" tm ON tm."tenant_id" = t."id" AND tm."is_default"
JOIN "bots" b ON b."tenant_id" = t."id" AND b."is_default"
JOIN "agents" a ON a."tenant_id" = t."id" AND a."bot_id" = b."id";

-- Every non-disconnected channel connection joins its tenant's default inbox.
INSERT INTO "inbox_connections" ("tenant_id", "inbox_id", "connection_id", "created_at")
SELECT c."tenant_id", i."id", c."id", now()
FROM "messaging_connections" c
JOIN "inboxes" i ON i."tenant_id" = c."tenant_id" AND i."is_default"
WHERE c."status" <> 'disconnected';

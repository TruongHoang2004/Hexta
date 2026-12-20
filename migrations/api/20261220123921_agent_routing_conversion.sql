-- Agents and connection routing (EPIC-013 R3, plan sections 5.1 and 5.2). Data only. Every inbox maps to one agent,
-- every connection of an inbox gets that agent, and the default inbox's agent becomes the tenant's default agent.
-- Inboxes, inbox_connections, bots and their agents are left in place (R7 drops what is no longer used).

-- 1. Every tenant, and every tenant id an agent names (agents have no foreign key to tenants since the bounded-context
--    split), has its default team: the agent foundation guarantees it; repaired here so no agent lacks a team.
INSERT INTO "teams" ("id", "tenant_id", "name", "is_default", "created_at", "updated_at")
SELECT gen_random_uuid(), x."tenant_id", 'Sales', true, now(), now()
FROM (SELECT "id" AS "tenant_id" FROM "tenants" UNION SELECT "tenant_id" FROM "agents") x
WHERE NOT EXISTS (SELECT 1 FROM "teams" tm WHERE tm."tenant_id" = x."tenant_id" AND tm."is_default");

-- 2. Names come from the bots; every agent starts in its tenant's default team.
UPDATE "agents" a SET "name" = b."name" FROM "bots" b WHERE b."tenant_id" = a."tenant_id" AND b."id" = a."bot_id";
UPDATE "agents" a SET "team_id" = tm."id" FROM "teams" tm WHERE tm."tenant_id" = a."tenant_id" AND tm."is_default";

-- 3. A team bot's agent becomes a team agent of the bot's team, same agent id (E11). The bot row keeps agent_id.
UPDATE "agents" a SET "type" = 'team', "kind" = 'team', "bot_id" = NULL, "team_id" = b."team_id"
FROM "bots" b
WHERE b."tenant_id" = a."tenant_id" AND b."id" = a."bot_id" AND a."type" = 'bot' AND a."kind" = 'team' AND b."team_id" IS NOT NULL;

-- 4. Each inbox maps to its first agent when that is an AI bot agent (enabled or not) or a converted team agent;
--    otherwise (no first agent, a person, a script bot) to a team agent of its fallback team (E11).
CREATE TEMPORARY TABLE "r3_inbox_agent" AS
SELECT i."tenant_id", i."id" AS "inbox_id", i."fallback_team_id", i."is_default", i."turn_inactivity_minutes" AS "minutes", i."created_at",
  CASE WHEN a."type" = 'bot' AND a."kind" = 'ai' THEN a."id" WHEN a."type" = 'team' THEN a."id" END AS "agent_id"
FROM "inboxes" i LEFT JOIN "agents" a ON a."tenant_id" = i."tenant_id" AND a."id" = i."first_agent_id";

-- 5. One new team agent, named after the team, for every team an inbox falls back to without a bot, and for the
--    default team of a tenant without a default inbox (it becomes that tenant's default agent).
CREATE TEMPORARY TABLE "r3_team_agent" AS
SELECT DISTINCT "tenant_id", "fallback_team_id" AS "team_id" FROM "r3_inbox_agent" WHERE "agent_id" IS NULL;
INSERT INTO "r3_team_agent" ("tenant_id", "team_id")
SELECT t."id", tm."id" FROM "tenants" t JOIN "teams" tm ON tm."tenant_id" = t."id" AND tm."is_default"
WHERE NOT EXISTS (SELECT 1 FROM "r3_inbox_agent" x WHERE x."tenant_id" = t."id" AND x."is_default")
  AND NOT EXISTS (SELECT 1 FROM "r3_team_agent" y WHERE y."tenant_id" = t."id" AND y."team_id" = tm."id");
ALTER TABLE "r3_team_agent" ADD COLUMN "agent_id" uuid;
UPDATE "r3_team_agent" SET "agent_id" = gen_random_uuid();
INSERT INTO "agents" ("id", "tenant_id", "type", "kind", "status", "review_policy", "name", "team_id", "session_inactivity_minutes", "created_at", "updated_at")
SELECT r."agent_id", r."tenant_id", 'team', 'team', 'active', 'none', tm."name", r."team_id",
  COALESCE((SELECT max(x."minutes") FROM "r3_inbox_agent" x WHERE x."tenant_id" = r."tenant_id" AND x."fallback_team_id" = r."team_id" AND x."agent_id" IS NULL), 1440),
  now(), now()
FROM "r3_team_agent" r JOIN "teams" tm ON tm."tenant_id" = r."tenant_id" AND tm."id" = r."team_id";
UPDATE "r3_inbox_agent" x SET "agent_id" = r."agent_id" FROM "r3_team_agent" r
WHERE x."agent_id" IS NULL AND r."tenant_id" = x."tenant_id" AND r."team_id" = x."fallback_team_id";

-- 6. An AI bot agent takes the fallback team of the inbox it is first on (the default inbox's, else the oldest) and
--    the largest inactivity window among its inboxes; a converted team agent keeps its team and takes the window.
UPDATE "agents" a SET
  "team_id" = CASE WHEN a."type" = 'bot' THEN f."fallback_team_id" ELSE a."team_id" END,
  "session_inactivity_minutes" = f."minutes"
FROM (
  SELECT DISTINCT ON ("tenant_id", "agent_id") "tenant_id", "agent_id", "fallback_team_id",
    max("minutes") OVER (PARTITION BY "tenant_id", "agent_id") AS "minutes"
  FROM "r3_inbox_agent"
  ORDER BY "tenant_id", "agent_id", "is_default" DESC, "created_at", "inbox_id"
) f
WHERE a."tenant_id" = f."tenant_id" AND a."id" = f."agent_id" AND a."type" IN ('bot', 'team')
  AND NOT EXISTS (SELECT 1 FROM "r3_team_agent" r WHERE r."agent_id" = a."id");

-- 7. The default agent: the agent the default inbox maps to, else the default team's new team agent.
UPDATE "agents" a SET "is_default" = true FROM "r3_inbox_agent" x
WHERE x."is_default" AND a."tenant_id" = x."tenant_id" AND a."id" = x."agent_id";
UPDATE "agents" a SET "is_default" = true FROM "r3_team_agent" r JOIN "teams" tm ON tm."tenant_id" = r."tenant_id" AND tm."id" = r."team_id" AND tm."is_default"
WHERE a."id" = r."agent_id"
  AND NOT EXISTS (SELECT 1 FROM "agents" d WHERE d."tenant_id" = a."tenant_id" AND d."is_default");

-- 8. Every connection of an inbox routes to the inbox's agent. A connection without a row resolves to the default
--    agent at read time.
INSERT INTO "connection_agents" ("connection_id", "tenant_id", "agent_id", "created_at", "updated_at")
SELECT ic."connection_id", ic."tenant_id", x."agent_id", now(), now()
FROM "inbox_connections" ic JOIN "r3_inbox_agent" x ON x."tenant_id" = ic."tenant_id" AND x."inbox_id" = ic."inbox_id";

-- 9. Report an agent that served inboxes with different fallback teams or windows (the first inbox's team and the
--    largest window were kept).
DO $$
DECLARE n integer;
BEGIN
  SELECT count(*) INTO n FROM (
    SELECT "tenant_id", "agent_id" FROM "r3_inbox_agent" GROUP BY 1, 2
    HAVING count(DISTINCT "fallback_team_id") > 1 OR count(DISTINCT "minutes") > 1
  ) d;
  IF n > 0 THEN
    RAISE NOTICE 'agent_routing_conversion: % agents served inboxes with different fallback teams or windows', n;
  END IF;
END
$$;

DROP TABLE "r3_team_agent";
DROP TABLE "r3_inbox_agent";

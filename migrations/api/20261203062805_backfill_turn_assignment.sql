-- Backfill the agent-model assignment of every turn (agent-based conversation migration P3). Data only; the columns
-- are new and NULL. The mapping is the one the API writes on every turn change (repository turnAssignmentColumns,
-- types.TurnAssignmentFor) and the one the read-only checker (cmd/turn-assignment-check) compares against:
--   open turn, bot handles it (control system, no assignee, needs_human false) -> the tenant's default bot agent;
--   open turn held by a member (control sales + assignee)                     -> that member's human agent, Sales team;
--   any other open turn (waiting for staff)                                    -> no agent (team queue), Sales team;
--   closed turn                                                                -> the agent of last_handler_id, no team;
--   every turn: inbox_id = the inbox holding the thread's connection, else the tenant's default inbox.
-- A reference that does not exist (e.g. an assignee without a human agent) stays NULL; the checker reports it.
UPDATE "messaging_turns" t SET
  "assignee_agent_id" = CASE
    WHEN t."lifecycle" = 'closed' THEN ha."id"
    WHEN t."control" = 'system' AND t."assignee_id" IS NULL AND NOT t."needs_human" THEN ba."id"
    WHEN t."control" = 'sales' AND t."assignee_id" IS NOT NULL THEN ma."id"
  END,
  "team_id" = CASE
    WHEN t."lifecycle" = 'open' AND NOT (t."control" = 'system' AND t."assignee_id" IS NULL AND NOT t."needs_human") THEN tm."id"
  END,
  "inbox_id" = COALESCE(ic."inbox_id", di."id")
FROM "messaging_turns" s
JOIN "messaging_threads" th ON th."tenant_id" = s."tenant_id" AND th."id" = s."thread_id"
LEFT JOIN "inbox_connections" ic ON ic."tenant_id" = th."tenant_id" AND ic."connection_id" = th."connection_id"
LEFT JOIN "inboxes" di ON di."tenant_id" = s."tenant_id" AND di."is_default"
LEFT JOIN "teams" tm ON tm."tenant_id" = s."tenant_id" AND tm."is_default"
LEFT JOIN "bots" b ON b."tenant_id" = s."tenant_id" AND b."is_default"
LEFT JOIN "agents" ba ON ba."tenant_id" = s."tenant_id" AND ba."bot_id" = b."id"
LEFT JOIN "agents" ma ON ma."tenant_id" = s."tenant_id" AND ma."member_id" = s."assignee_id"
LEFT JOIN "agents" ha ON ha."tenant_id" = s."tenant_id" AND ha."member_id" = s."last_handler_id"
WHERE s."tenant_id" = t."tenant_id" AND s."id" = t."id";

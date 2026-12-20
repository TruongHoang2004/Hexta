-- Number existing conversation messages per thread (EPIC-013 R1, plan section R1). Data only; the columns are new.
--
-- 1. Every non-draft message gets a dense per-thread number in (turn_id, id) order. Turn and message IDs are both
--    UUIDv7, so each stored session stays one contiguous block, also where a replayed message was attached to a
--    closed turn after a later turn had opened. Drafts (E7) get no number.
WITH "numbered" AS (
  SELECT m."tenant_id", m."id",
    row_number() OVER (PARTITION BY m."tenant_id", m."thread_id" ORDER BY m."turn_id", m."id") AS "seq"
  FROM "messaging_messages" m
  WHERE m."draft_state" = 'none'
)
UPDATE "messaging_messages" m SET "thread_seq" = n."seq"
FROM "numbered" n
WHERE m."tenant_id" = n."tenant_id" AND m."id" = n."id";

-- 2. Each thread's last number given out is its message count.
UPDATE "messaging_threads" t SET "last_seq" = c."total"
FROM (
  SELECT "tenant_id", "thread_id", count(*) AS "total"
  FROM "messaging_messages"
  WHERE "draft_state" = 'none'
  GROUP BY "tenant_id", "thread_id"
) c
WHERE t."tenant_id" = c."tenant_id" AND t."id" = c."thread_id";

-- 3. Each turn covers its own messages: first_seq follows the messages of the earlier turns of its thread (in turn ID
--    order), last_seq is set for closed turns only, and a turn without messages gets the empty range right after the
--    previous turn (last_seq = first_seq - 1). opened_at is the turn's first message time, else its last activity.
WITH "own" AS (
  SELECT "tenant_id", "turn_id", count(*) AS "total", min("created_at") AS "first_at"
  FROM "messaging_messages"
  WHERE "draft_state" = 'none'
  GROUP BY "tenant_id", "turn_id"
), "ranged" AS (
  SELECT t."tenant_id", t."id", t."lifecycle", t."last_activity_at", COALESCE(o."total", 0) AS "total", o."first_at",
    COALESCE(sum(COALESCE(o."total", 0)) OVER (PARTITION BY t."tenant_id", t."thread_id" ORDER BY t."id"
      ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 0) AS "before"
  FROM "messaging_turns" t
  LEFT JOIN "own" o ON o."tenant_id" = t."tenant_id" AND o."turn_id" = t."id"
)
UPDATE "messaging_turns" t SET
  "first_seq" = r."before" + 1,
  "last_seq" = CASE WHEN r."lifecycle" = 'closed' THEN r."before" + r."total" END,
  "opened_at" = COALESCE(r."first_at", r."last_activity_at")
FROM "ranged" r
WHERE t."tenant_id" = r."tenant_id" AND t."id" = r."id";

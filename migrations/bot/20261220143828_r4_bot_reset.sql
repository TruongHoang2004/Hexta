-- EPIC-013 R4 (plan section 4, W1): data reset of the bot service database, the counterpart of
-- migrations/api/20261220143651_r4_conversation_reset. Data only; the schema changes follow in the next migration.
-- This history is applied nowhere yet, so it only keeps the two databases' histories in step.
--
-- DESTRUCTIVE and not reversible: bot runtime decisions name sessions that R4 deletes, and script and team bots are
-- gone (D9). AI bots, playbooks, test cases, scripts, knowledge and review examples stay. Every statement is a no-op
-- on an empty database.
TRUNCATE TABLE "bot_runtime_decisions";
DELETE FROM "tenant_reply_settings";
-- The playbook and test cases of a removed bot go with it (ON DELETE CASCADE).
DELETE FROM "bots" WHERE "brain" <> 'ai';

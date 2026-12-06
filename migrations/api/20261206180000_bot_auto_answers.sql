-- Per-bot AI answer opt-ins (channel routing plan B1): each AI bot carries its own auto_send_answers and
-- auto_send_written_answers opt-ins and its own readiness (staff-reviewed answers of that bot), so two inboxes can use
-- AI bots with different automation. Only an AI bot can opt in. The tenant settings columns stay as the reply-mode
-- facade's mirror of the default bot. The default bot takes over the tenant opt-ins, and AI answers recorded before
-- proposals named their bot are credited to the default bot (the only bot that answered before multiple bots).
-- Modify "bots" table
ALTER TABLE "bots" ADD COLUMN "auto_send_answers" boolean NOT NULL DEFAULT false, ADD COLUMN "auto_send_written_answers" boolean NOT NULL DEFAULT false;
UPDATE "bots" b SET "auto_send_answers" = s.auto_send_answers, "auto_send_written_answers" = s.auto_send_written_answers
  FROM "tenant_reply_settings" s WHERE s.tenant_id = b.tenant_id AND b.is_default AND b.brain = 'ai';
ALTER TABLE "bots" ADD CONSTRAINT "bots_auto_answers_check" CHECK (((brain)::text = 'ai'::text) OR NOT (auto_send_answers OR auto_send_written_answers));
UPDATE "messaging_reply_proposals" p SET "bot_agent_id" = a.id
  FROM "bots" b JOIN "agents" a ON a.tenant_id = b.tenant_id AND a.bot_id = b.id
  WHERE b.tenant_id = p.tenant_id AND b.is_default AND p.bot_agent_id IS NULL AND p.source = 'ai';

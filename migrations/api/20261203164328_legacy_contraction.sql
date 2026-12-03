-- Modify "messaging_reply_proposals" table
ALTER TABLE "messaging_reply_proposals" DROP COLUMN "attempts", DROP COLUMN "available_at";
-- Modify "tenant_reply_settings" table
ALTER TABLE "tenant_reply_settings" DROP CONSTRAINT "tenant_reply_settings_mode_check", DROP COLUMN "reply_mode";

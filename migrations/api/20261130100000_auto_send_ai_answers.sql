-- Modify "messaging_reply_proposals" table
ALTER TABLE "messaging_reply_proposals" ADD COLUMN "edited" boolean NULL;
-- Create index "idx_messaging_reply_proposals_ai_answers" to table: "messaging_reply_proposals"
CREATE INDEX "idx_messaging_reply_proposals_ai_answers" ON "messaging_reply_proposals" ("tenant_id", "updated_at") WHERE (((source)::text = 'ai'::text) AND ((route)::text = 'answer'::text) AND ((status)::text = ANY ((ARRAY['sent'::character varying, 'auto_sent'::character varying, 'discarded'::character varying])::text[])));
-- Modify "tenant_reply_settings" table
ALTER TABLE "tenant_reply_settings" ADD COLUMN "auto_send_answers" boolean NOT NULL DEFAULT false;

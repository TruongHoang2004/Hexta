-- Modify "messaging_conversation_views" table
ALTER TABLE "messaging_conversation_views" ADD COLUMN "avatar_media_id" uuid NULL;
-- Modify "messaging_messages" table
ALTER TABLE "messaging_messages" DROP CONSTRAINT "messaging_messages_body_content_check", ADD CONSTRAINT "messaging_messages_body_content_check" CHECK ((content_type = ANY (ARRAY['unsupported_media'::text, 'media'::text])) OR (char_length(body) >= 1)), DROP CONSTRAINT "messaging_messages_content_type_check", ADD CONSTRAINT "messaging_messages_content_type_check" CHECK (content_type = ANY (ARRAY['text'::text, 'unsupported_media'::text, 'media'::text]));
-- Modify "messaging_threads" table
ALTER TABLE "messaging_threads" ADD COLUMN "avatar_media_id" uuid NULL;
-- Create "messaging_message_attachments" table
CREATE TABLE "messaging_message_attachments" (
  "tenant_id" character varying(36) NOT NULL,
  "message_id" uuid NOT NULL,
  "position" smallint NOT NULL,
  "media_id" uuid NOT NULL,
  "kind" character varying(16) NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "message_id", "position"),
  CONSTRAINT "messaging_message_attachments_tenant_id_message_id_fkey" FOREIGN KEY ("tenant_id", "message_id") REFERENCES "messaging_messages" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "messaging_message_attachments_kind_check" CHECK ((kind)::text = ANY ((ARRAY['image'::character varying, 'video'::character varying, 'file'::character varying])::text[])),
  CONSTRAINT "messaging_message_attachments_position_check" CHECK (("position" >= 0) AND ("position" <= 9))
);
-- Create index "idx_messaging_message_attachments_media" to table: "messaging_message_attachments"
CREATE INDEX "idx_messaging_message_attachments_media" ON "messaging_message_attachments" ("tenant_id", "media_id");

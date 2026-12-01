-- Create "messaging_uploads" table
CREATE TABLE "messaging_uploads" (
  "tenant_id" character varying(36) NOT NULL,
  "media_id" uuid NOT NULL,
  "turn_id" uuid NOT NULL,
  "actor_id" character varying(255) NOT NULL,
  "kind" character varying(16) NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "media_id"),
  CONSTRAINT "messaging_uploads_tenant_id_turn_id_fkey" FOREIGN KEY ("tenant_id", "turn_id") REFERENCES "messaging_turns" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_uploads_kind_check" CHECK ((kind)::text = ANY ((ARRAY['image'::character varying, 'video'::character varying, 'file'::character varying])::text[]))
);

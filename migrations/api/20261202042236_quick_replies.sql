-- Create "quick_replies" table
CREATE TABLE "quick_replies" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "title" character varying(80) NOT NULL,
  "title_key" character varying(160) NOT NULL,
  "body" text NOT NULL,
  "version" bigint NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "quick_replies_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "quick_replies_body_check" CHECK ((char_length(body) >= 1) AND (char_length(body) <= 2000)),
  CONSTRAINT "quick_replies_title_check" CHECK ((char_length((title)::text) >= 1) AND (char_length((title)::text) <= 80)),
  CONSTRAINT "quick_replies_title_key_check" CHECK (char_length((title_key)::text) >= 1),
  CONSTRAINT "quick_replies_version_check" CHECK (version > 0)
);
-- Create index "uq_quick_replies_tenant_title_key" to table: "quick_replies"
CREATE UNIQUE INDEX "uq_quick_replies_tenant_title_key" ON "quick_replies" ("tenant_id", "title_key");

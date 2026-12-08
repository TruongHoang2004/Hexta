-- Modify "publishing_posts" table
ALTER TABLE "publishing_posts" ADD COLUMN "library_item_id" uuid NULL, ADD COLUMN "archive_item" boolean NOT NULL DEFAULT false;
-- Create "publishing_library_items" table
CREATE TABLE "publishing_library_items" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "channel_id" uuid NULL,
  "title" text NOT NULL DEFAULT '',
  "content" text NOT NULL DEFAULT '',
  "link_url" text NOT NULL DEFAULT '',
  "media_kind" text NOT NULL DEFAULT '',
  "reel" boolean NOT NULL DEFAULT false,
  "publish_count" integer NOT NULL DEFAULT 0,
  "last_published_at" timestamptz NULL,
  "archived_at" timestamptz NULL,
  "version" bigint NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "publishing_library_items_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "publishing_library_items_channel_fkey" FOREIGN KEY ("tenant_id", "channel_id") REFERENCES "channels" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "publishing_library_items_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "publishing_library_items_media_kind_check" CHECK (media_kind = ANY (ARRAY[''::text, 'image'::text, 'video'::text])),
  CONSTRAINT "publishing_library_items_version_check" CHECK (version > 0)
);
-- Create index "idx_publishing_library_items_list" to table: "publishing_library_items"
CREATE INDEX "idx_publishing_library_items_list" ON "publishing_library_items" ("tenant_id", "updated_at" DESC);
-- Create "publishing_library_media" table
CREATE TABLE "publishing_library_media" (
  "tenant_id" character varying(36) NOT NULL,
  "item_id" uuid NOT NULL,
  "position" integer NOT NULL,
  "media_id" uuid NOT NULL,
  PRIMARY KEY ("item_id", "position"),
  CONSTRAINT "publishing_library_media_item_fkey" FOREIGN KEY ("tenant_id", "item_id") REFERENCES "publishing_library_items" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_publishing_library_media_object" to table: "publishing_library_media"
CREATE INDEX "idx_publishing_library_media_object" ON "publishing_library_media" ("tenant_id", "media_id");

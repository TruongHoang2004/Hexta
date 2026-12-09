-- Create "publishing_post_media" table
CREATE TABLE "publishing_post_media" (
  "tenant_id" character varying(36) NOT NULL,
  "post_id" uuid NOT NULL,
  "position" integer NOT NULL,
  "media_id" uuid NOT NULL,
  PRIMARY KEY ("post_id", "position"),
  CONSTRAINT "publishing_post_media_post_fkey" FOREIGN KEY ("tenant_id", "post_id") REFERENCES "publishing_posts" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_publishing_post_media_object" to table: "publishing_post_media"
CREATE INDEX "idx_publishing_post_media_object" ON "publishing_post_media" ("tenant_id", "media_id");
-- Create "publishing_uploads" table
CREATE TABLE "publishing_uploads" (
  "tenant_id" character varying(36) NOT NULL,
  "media_id" uuid NOT NULL,
  "actor_id" character varying(255) NOT NULL,
  "pinned" boolean NOT NULL DEFAULT false,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "media_id"),
  CONSTRAINT "publishing_uploads_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION
);
-- Create index "idx_publishing_uploads_pinned" to table: "publishing_uploads"
CREATE INDEX "idx_publishing_uploads_pinned" ON "publishing_uploads" ("created_at") WHERE pinned;

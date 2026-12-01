-- Modify "objects" table
ALTER TABLE "media"."objects" ADD COLUMN "purged_at" timestamptz NULL;
-- Create index "objects_purge_idx" to table: "objects"
CREATE INDEX "objects_purge_idx" ON "media"."objects" ("updated_at") WHERE ((((status)::text = 'deleted'::text) OR ((status)::text = 'failed'::text)) AND (purged_at IS NULL));

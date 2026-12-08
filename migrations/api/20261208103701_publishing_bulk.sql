-- Drop index "uq_publishing_posts_request" from table: "publishing_posts"
DROP INDEX "uq_publishing_posts_request";
-- Modify "publishing_posts" table
ALTER TABLE "publishing_posts" ADD COLUMN "bulk_index" integer NOT NULL DEFAULT 0;
-- Create index "uq_publishing_posts_request" to table: "publishing_posts"
CREATE UNIQUE INDEX "uq_publishing_posts_request" ON "publishing_posts" ("tenant_id", "created_by", "client_request_id", "channel_id", "bulk_index") WHERE (client_request_id IS NOT NULL);

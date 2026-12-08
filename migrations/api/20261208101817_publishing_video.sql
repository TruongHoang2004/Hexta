-- Modify "publishing_posts" table
ALTER TABLE "publishing_posts" ADD CONSTRAINT "publishing_posts_media_kind_check" CHECK (media_kind = ANY (ARRAY[''::text, 'image'::text, 'video'::text])), ADD COLUMN "media_kind" text NOT NULL DEFAULT '', ADD COLUMN "reel" boolean NOT NULL DEFAULT false;
-- Modify "publishing_uploads" table
ALTER TABLE "publishing_uploads" ADD CONSTRAINT "publishing_uploads_kind_check" CHECK (kind = ANY (ARRAY['image'::text, 'video'::text])), ADD COLUMN "kind" text NOT NULL DEFAULT 'image';

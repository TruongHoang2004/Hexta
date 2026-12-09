-- Modify "objects" table
ALTER TABLE "media"."objects" ADD COLUMN "pinned" boolean NOT NULL DEFAULT false;

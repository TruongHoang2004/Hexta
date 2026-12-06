-- Modify "knowledge_sources" table
ALTER TABLE "ai_runtime"."knowledge_sources" ADD CONSTRAINT "knowledge_sources_tags_check" CHECK (cardinality(tags) <= 10), ADD COLUMN "tags" text[] NOT NULL DEFAULT '{}';

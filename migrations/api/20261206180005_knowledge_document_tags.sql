-- Modify "knowledge_documents" table
ALTER TABLE "knowledge_documents" ADD CONSTRAINT "knowledge_documents_tags_check" CHECK ((jsonb_typeof(tags) = 'array'::text) AND (jsonb_array_length(tags) <= 10)), ADD COLUMN "tags" jsonb NOT NULL DEFAULT '[]';

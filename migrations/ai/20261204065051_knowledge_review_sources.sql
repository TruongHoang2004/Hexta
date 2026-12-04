-- Modify "knowledge_sources" table
ALTER TABLE "ai_runtime"."knowledge_sources" DROP CONSTRAINT "knowledge_sources_type_check", ADD CONSTRAINT "knowledge_sources_type_check" CHECK (source_type = ANY (ARRAY['product'::text, 'document'::text, 'script'::text, 'review'::text]));

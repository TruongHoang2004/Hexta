-- Add new schema named "media"
CREATE SCHEMA "media";
-- Create "objects" table
CREATE TABLE "media"."objects" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "kind" character varying(16) NOT NULL,
  "source" character varying(16) NOT NULL,
  "status" character varying(16) NOT NULL,
  "idempotency_key" character varying(128) NOT NULL,
  "content_type" character varying(100) NULL,
  "size_bytes" bigint NULL,
  "sha256" character(64) NULL,
  "width" integer NULL,
  "height" integer NULL,
  "duration_ms" integer NULL,
  "filename" character varying(255) NULL,
  "error_code" character varying(64) NULL,
  "attempts" integer NOT NULL DEFAULT 0,
  "available_at" timestamptz NOT NULL,
  "lease_until" timestamptz NULL,
  "fence" bigint NOT NULL DEFAULT 0,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "ready_at" timestamptz NULL,
  "expires_at" timestamptz NULL,
  "deleted_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "objects_tenant_id_idempotency_key_key" UNIQUE ("tenant_id", "idempotency_key"),
  CONSTRAINT "objects_check" CHECK ((filename IS NULL) OR ((kind)::text = 'file'::text)),
  CONSTRAINT "objects_check1" CHECK (((kind)::text = 'avatar'::text) OR (expires_at IS NOT NULL)),
  CONSTRAINT "objects_image_size_check" CHECK ((size_bytes IS NULL) OR (size_bytes <= 10485760) OR ((kind)::text = 'video'::text) OR ((kind)::text = 'file'::text)),
  CONSTRAINT "objects_kind_check" CHECK ((kind)::text = ANY ((ARRAY['avatar'::character varying, 'image'::character varying, 'video'::character varying, 'file'::character varying])::text[])),
  CONSTRAINT "objects_size_bytes_check" CHECK ((size_bytes IS NULL) OR ((size_bytes >= 0) AND (size_bytes <= 104857600))),
  CONSTRAINT "objects_source_check" CHECK ((source)::text = ANY ((ARRAY['remote'::character varying, 'upload'::character varying])::text[])),
  CONSTRAINT "objects_status_check" CHECK ((status)::text = ANY ((ARRAY['pending'::character varying, 'processing'::character varying, 'ready'::character varying, 'failed'::character varying, 'deleted'::character varying])::text[]))
);
-- Create index "objects_queue_idx" to table: "objects"
CREATE INDEX "objects_queue_idx" ON "media"."objects" ("available_at") WHERE (((status)::text = 'pending'::text) OR ((status)::text = 'processing'::text));
-- Create index "objects_retention_idx" to table: "objects"
CREATE INDEX "objects_retention_idx" ON "media"."objects" ("expires_at") WHERE ((status)::text <> 'deleted'::text);
-- Create index "objects_tenant_created_idx" to table: "objects"
CREATE INDEX "objects_tenant_created_idx" ON "media"."objects" ("tenant_id", "created_at");
-- Create "remote_sources" table
CREATE TABLE "media"."remote_sources" (
  "object_id" uuid NOT NULL,
  "url_ciphertext" bytea NOT NULL,
  "expires_at" timestamptz NOT NULL,
  PRIMARY KEY ("object_id"),
  CONSTRAINT "remote_sources_object_id_fkey" FOREIGN KEY ("object_id") REFERENCES "media"."objects" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create "variants" table
CREATE TABLE "media"."variants" (
  "object_id" uuid NOT NULL,
  "name" character varying(16) NOT NULL,
  "r2_key" character varying(300) NOT NULL,
  "content_type" character varying(100) NOT NULL,
  "size_bytes" bigint NOT NULL,
  "width" integer NULL,
  "height" integer NULL,
  PRIMARY KEY ("object_id", "name"),
  CONSTRAINT "variants_object_id_fkey" FOREIGN KEY ("object_id") REFERENCES "media"."objects" ("id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "variants_name_check" CHECK ((name)::text = ANY ((ARRAY['full'::character varying, 'thumb'::character varying, 'small'::character varying, 'poster'::character varying, 'original'::character varying])::text[])),
  CONSTRAINT "variants_size_bytes_check" CHECK (size_bytes >= 0)
);

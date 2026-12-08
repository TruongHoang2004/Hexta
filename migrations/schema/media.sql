-- Desired schema of the media service (database hexta_media, login hexta_media). History: migrations/media.
-- Design: agentic-memory/designs/2026-12-01_media-service_design.md section 3.1.
CREATE SCHEMA "media";
CREATE TABLE "media"."objects" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 kind varchar(16) NOT NULL CHECK(kind IN ('avatar','image','video','file')),
 source varchar(16) NOT NULL CHECK(source IN ('remote','upload')),
 status varchar(16) NOT NULL CHECK(status IN ('pending','processing','ready','failed','deleted')),
 idempotency_key varchar(128) NOT NULL,
 -- Sniffed from magic bytes, never the declared type.
 content_type varchar(100) NULL,
 -- Limits: images and avatars 10 MB, videos and files 100 MB.
 size_bytes bigint NULL CHECK(size_bytes IS NULL OR (size_bytes >= 0 AND size_bytes <= 104857600)),
 sha256 char(64) NULL,
 width int NULL,
 height int NULL,
 duration_ms int NULL,
 -- Sanitized; files only.
 filename varchar(255) NULL CHECK(filename IS NULL OR kind = 'file'),
 error_code varchar(64) NULL,
 -- Job queue: leased with a fence, retried with exponential backoff (at most 6 attempts). An upload that is not
 -- completed yet waits with available_at = 'infinity'.
 attempts int NOT NULL DEFAULT 0,
 available_at timestamptz NOT NULL,
 lease_until timestamptz NULL,
 fence bigint NOT NULL DEFAULT 0,
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL,
 ready_at timestamptz NULL,
 expires_at timestamptz NULL,
 deleted_at timestamptz NULL,
 -- Set once every R2 key under the object's prefix is removed (deleted or failed objects); NULL means pending.
 purged_at timestamptz NULL,
 -- A pinned object is not removed by retention (a post still needs it). Explicit deletion still applies.
 pinned boolean NOT NULL DEFAULT false,
 UNIQUE(tenant_id,idempotency_key),
 CHECK(kind = 'avatar' OR expires_at IS NOT NULL),
 CONSTRAINT "objects_image_size_check" CHECK(size_bytes IS NULL OR size_bytes <= 10485760 OR kind = 'video' OR kind = 'file')
);
CREATE INDEX "objects_queue_idx" ON "media"."objects"(available_at) WHERE status = 'pending' OR status = 'processing';
CREATE INDEX "objects_retention_idx" ON "media"."objects"(expires_at) WHERE status <> 'deleted';
CREATE INDEX "objects_tenant_created_idx" ON "media"."objects"(tenant_id,created_at);
-- Purge queue: deleted or failed objects whose R2 prefix has not been removed yet.
CREATE INDEX "objects_purge_idx" ON "media"."objects"(updated_at) WHERE (status = 'deleted' OR status = 'failed') AND purged_at IS NULL;
-- The remote URL of a pending remote job, sealed with MEDIA_URL_KEY (AES-256-GCM, object id as associated data).
-- Deleted once the download succeeds or finally fails.
CREATE TABLE "media"."remote_sources" (
 object_id uuid PRIMARY KEY REFERENCES "media"."objects"(id) ON DELETE CASCADE,
 url_ciphertext bytea NOT NULL,
 expires_at timestamptz NOT NULL
);
CREATE TABLE "media"."variants" (
 object_id uuid NOT NULL REFERENCES "media"."objects"(id) ON DELETE CASCADE,
 name varchar(16) NOT NULL CHECK(name IN ('full','thumb','small','poster','original')),
 r2_key varchar(300) NOT NULL,
 content_type varchar(100) NOT NULL,
 size_bytes bigint NOT NULL CHECK(size_bytes >= 0),
 width int NULL,
 height int NULL,
 PRIMARY KEY(object_id,name)
);

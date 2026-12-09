-- Create "publishing_channel_refs" table
CREATE TABLE "public"."publishing_channel_refs" (
  "tenant_id" character varying(36) NOT NULL,
  "channel_id" uuid NOT NULL,
  "platform" text NOT NULL,
  "account_id" text NOT NULL,
  "account_name" text NOT NULL DEFAULT '',
  "account_username" text NOT NULL DEFAULT '',
  "granted_scopes" text NOT NULL DEFAULT '',
  "active" boolean NOT NULL DEFAULT true,
  "source_version" bigint NOT NULL,
  "updated_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY ("tenant_id", "channel_id"),
  CONSTRAINT "publishing_channel_refs_source_version_check" CHECK (source_version >= 0)
);
-- Create index "idx_publishing_channel_refs_platform" to table: "publishing_channel_refs"
CREATE INDEX "idx_publishing_channel_refs_platform" ON "public"."publishing_channel_refs" ("tenant_id", "platform") WHERE active;
-- Create "publishing_outbox" table
CREATE TABLE "public"."publishing_outbox" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "event_type" character varying(64) NOT NULL,
  "aggregate_id" character varying(36) NOT NULL,
  "payload" jsonb NOT NULL,
  "state" character varying(20) NOT NULL DEFAULT 'pending',
  "attempts" integer NOT NULL DEFAULT 0,
  "fence" bigint NOT NULL DEFAULT 0,
  "available_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "created_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  "published_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "chk_publishing_outbox_state" CHECK ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text, ('published'::character varying)::text, ('failed'::character varying)::text, ('cancelled'::character varying)::text]))
);
-- Create index "idx_publishing_outbox_pending" to table: "publishing_outbox"
CREATE INDEX "idx_publishing_outbox_pending" ON "public"."publishing_outbox" ("available_at") WHERE ((state)::text = ANY (ARRAY[('pending'::character varying)::text, ('leased'::character varying)::text]));
-- Create "publishing_posts" table
CREATE TABLE "public"."publishing_posts" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "channel_id" uuid NOT NULL,
  "batch_id" uuid NULL,
  "client_request_id" uuid NULL,
  "content" text NOT NULL DEFAULT '',
  "link_url" text NOT NULL DEFAULT '',
  "media_kind" text NOT NULL DEFAULT '',
  "reel" boolean NOT NULL DEFAULT false,
  "status" text NOT NULL,
  "scheduled_at" timestamptz NULL,
  "version" bigint NOT NULL,
  "content_revision" bigint NOT NULL,
  "approved_revision" bigint NOT NULL DEFAULT 0,
  "created_by" character varying(255) NOT NULL,
  "scheduled_by" character varying(255) NOT NULL DEFAULT '',
  "reviewed_by" character varying(255) NOT NULL DEFAULT '',
  "review_note" text NOT NULL DEFAULT '',
  "reviewed_at" timestamptz NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "attempt_id" uuid NULL,
  "external_post_id" text NOT NULL DEFAULT '',
  "error_category" text NOT NULL DEFAULT '',
  "error_code" text NOT NULL DEFAULT '',
  "retry_count" integer NOT NULL DEFAULT 0,
  "retry_at" timestamptz NULL,
  "library_item_id" uuid NULL,
  "archive_item" boolean NOT NULL DEFAULT false,
  "bulk_index" integer NOT NULL DEFAULT 0,
  PRIMARY KEY ("id"),
  CONSTRAINT "publishing_posts_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "publishing_posts_check" CHECK ((status <> ALL (ARRAY['pending_approval'::text, 'scheduled'::text, 'publishing'::text, 'processing'::text, 'published'::text])) OR (scheduled_at IS NOT NULL)),
  CONSTRAINT "publishing_posts_content_revision_check" CHECK (content_revision > 0),
  CONSTRAINT "publishing_posts_media_kind_check" CHECK (media_kind = ANY (ARRAY[''::text, 'image'::text, 'video'::text])),
  CONSTRAINT "publishing_posts_status_check" CHECK (status = ANY (ARRAY['draft'::text, 'pending_approval'::text, 'rejected'::text, 'scheduled'::text, 'publishing'::text, 'processing'::text, 'published'::text, 'failed'::text, 'unknown'::text, 'cancelled'::text])),
  CONSTRAINT "publishing_posts_version_check" CHECK (version > 0)
);
-- Create index "idx_publishing_posts_calendar" to table: "publishing_posts"
CREATE INDEX "idx_publishing_posts_calendar" ON "public"."publishing_posts" ("tenant_id", "scheduled_at");
-- Create index "idx_publishing_posts_due" to table: "publishing_posts"
CREATE INDEX "idx_publishing_posts_due" ON "public"."publishing_posts" ((COALESCE(retry_at, scheduled_at))) WHERE (status = 'scheduled'::text);
-- Create index "uq_publishing_posts_request" to table: "publishing_posts"
CREATE UNIQUE INDEX "uq_publishing_posts_request" ON "public"."publishing_posts" ("tenant_id", "created_by", "client_request_id", "channel_id", "bulk_index") WHERE (client_request_id IS NOT NULL);
-- Create "publishing_uploads" table
CREATE TABLE "public"."publishing_uploads" (
  "tenant_id" character varying(36) NOT NULL,
  "media_id" uuid NOT NULL,
  "actor_id" character varying(255) NOT NULL,
  "kind" text NOT NULL DEFAULT 'image',
  "pinned" boolean NOT NULL DEFAULT false,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "media_id"),
  CONSTRAINT "publishing_uploads_kind_check" CHECK (kind = ANY (ARRAY['image'::text, 'video'::text]))
);
-- Create index "idx_publishing_uploads_pinned" to table: "publishing_uploads"
CREATE INDEX "idx_publishing_uploads_pinned" ON "public"."publishing_uploads" ("created_at") WHERE pinned;
-- Create "publishing_attempts" table
CREATE TABLE "public"."publishing_attempts" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "post_id" uuid NOT NULL,
  "status" text NOT NULL,
  "error_category" text NOT NULL DEFAULT '',
  "error_code" text NOT NULL DEFAULT '',
  "external_post_id" text NOT NULL DEFAULT '',
  "expires_at" timestamptz NOT NULL,
  "created_at" timestamptz NOT NULL,
  "completed_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "publishing_attempts_post_fkey" FOREIGN KEY ("tenant_id", "post_id") REFERENCES "public"."publishing_posts" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "publishing_attempts_status_check" CHECK (status = ANY (ARRAY['sent'::text, 'processing'::text, 'published'::text, 'failed'::text, 'unknown'::text]))
);
-- Create index "idx_publishing_attempts_open" to table: "publishing_attempts"
CREATE INDEX "idx_publishing_attempts_open" ON "public"."publishing_attempts" ("expires_at") WHERE (status = ANY (ARRAY['sent'::text, 'processing'::text]));
-- Create index "idx_publishing_attempts_post" to table: "publishing_attempts"
CREATE INDEX "idx_publishing_attempts_post" ON "public"."publishing_attempts" ("tenant_id", "post_id");
-- Create "publishing_groups" table
CREATE TABLE "public"."publishing_groups" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" text NOT NULL,
  "name_key" text NOT NULL,
  "require_approval" boolean NOT NULL DEFAULT false,
  "version" bigint NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "publishing_groups_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "publishing_groups_tenant_id_name_key_key" UNIQUE ("tenant_id", "name_key"),
  CONSTRAINT "publishing_groups_version_check" CHECK (version > 0)
);
-- Create "publishing_group_channels" table
CREATE TABLE "public"."publishing_group_channels" (
  "tenant_id" character varying(36) NOT NULL,
  "group_id" uuid NOT NULL,
  "channel_id" uuid NOT NULL,
  PRIMARY KEY ("group_id", "channel_id"),
  CONSTRAINT "publishing_group_channels_group_fkey" FOREIGN KEY ("tenant_id", "group_id") REFERENCES "public"."publishing_groups" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create "publishing_group_members" table
CREATE TABLE "public"."publishing_group_members" (
  "tenant_id" character varying(36) NOT NULL,
  "group_id" uuid NOT NULL,
  "user_id" character varying(255) NOT NULL,
  "role" text NOT NULL,
  PRIMARY KEY ("group_id", "user_id"),
  CONSTRAINT "publishing_group_members_group_fkey" FOREIGN KEY ("tenant_id", "group_id") REFERENCES "public"."publishing_groups" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "publishing_group_members_role_check" CHECK (role = ANY (ARRAY['manager'::text, 'approver'::text, 'editor'::text, 'viewer'::text]))
);
-- Create "publishing_library_items" table
CREATE TABLE "public"."publishing_library_items" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "channel_id" uuid NULL,
  "title" text NOT NULL DEFAULT '',
  "content" text NOT NULL DEFAULT '',
  "link_url" text NOT NULL DEFAULT '',
  "media_kind" text NOT NULL DEFAULT '',
  "reel" boolean NOT NULL DEFAULT false,
  "publish_count" integer NOT NULL DEFAULT 0,
  "last_published_at" timestamptz NULL,
  "archived_at" timestamptz NULL,
  "version" bigint NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "publishing_library_items_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "publishing_library_items_media_kind_check" CHECK (media_kind = ANY (ARRAY[''::text, 'image'::text, 'video'::text])),
  CONSTRAINT "publishing_library_items_version_check" CHECK (version > 0)
);
-- Create index "idx_publishing_library_items_list" to table: "publishing_library_items"
CREATE INDEX "idx_publishing_library_items_list" ON "public"."publishing_library_items" ("tenant_id", "updated_at" DESC);
-- Create "publishing_library_media" table
CREATE TABLE "public"."publishing_library_media" (
  "tenant_id" character varying(36) NOT NULL,
  "item_id" uuid NOT NULL,
  "position" integer NOT NULL,
  "media_id" uuid NOT NULL,
  PRIMARY KEY ("item_id", "position"),
  CONSTRAINT "publishing_library_media_item_fkey" FOREIGN KEY ("tenant_id", "item_id") REFERENCES "public"."publishing_library_items" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_publishing_library_media_object" to table: "publishing_library_media"
CREATE INDEX "idx_publishing_library_media_object" ON "public"."publishing_library_media" ("tenant_id", "media_id");
-- Create "publishing_post_media" table
CREATE TABLE "public"."publishing_post_media" (
  "tenant_id" character varying(36) NOT NULL,
  "post_id" uuid NOT NULL,
  "position" integer NOT NULL,
  "media_id" uuid NOT NULL,
  PRIMARY KEY ("post_id", "position"),
  CONSTRAINT "publishing_post_media_post_fkey" FOREIGN KEY ("tenant_id", "post_id") REFERENCES "public"."publishing_posts" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_publishing_post_media_object" to table: "publishing_post_media"
CREATE INDEX "idx_publishing_post_media_object" ON "public"."publishing_post_media" ("tenant_id", "media_id");
-- Create "publishing_reviews" table
CREATE TABLE "public"."publishing_reviews" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "post_id" uuid NOT NULL,
  "reviewer_id" character varying(255) NOT NULL,
  "decision" text NOT NULL,
  "note" text NOT NULL DEFAULT '',
  "revision" bigint NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "publishing_reviews_post_fkey" FOREIGN KEY ("tenant_id", "post_id") REFERENCES "public"."publishing_posts" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "publishing_reviews_decision_check" CHECK (decision = ANY (ARRAY['approved'::text, 'rejected'::text]))
);

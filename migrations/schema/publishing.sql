-- Desired schema of the publishing service database (hexta_publishing), DDD separation plan phase 3. It owns the ten
-- publishing_* tables moved out of the API database, its own outbox, and a local projection of channels. There are no
-- foreign keys to other contexts: tenants and members are validated through the identity/membership contract, channels
-- through publishing_channel_refs, media through the media service.
-- A channel group gives its members a publishing role on its channels.
CREATE TABLE "publishing_groups" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 name text NOT NULL,
 name_key text NOT NULL,
 require_approval boolean NOT NULL DEFAULT false,
 version bigint NOT NULL CHECK(version>0),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(tenant_id,id),
 UNIQUE(tenant_id,name_key)
);

CREATE TABLE "publishing_group_channels" (
 tenant_id varchar(36) NOT NULL,
 group_id uuid NOT NULL,
 channel_id uuid NOT NULL,
 PRIMARY KEY(group_id,channel_id),
 CONSTRAINT "publishing_group_channels_group_fkey" FOREIGN KEY(tenant_id,group_id) REFERENCES publishing_groups(tenant_id,id) ON DELETE CASCADE
);

-- Membership is checked against tenant_members when read, so removing someone from the tenant needs no cleanup here.
CREATE TABLE "publishing_group_members" (
 tenant_id varchar(36) NOT NULL,
 group_id uuid NOT NULL,
 user_id varchar(255) NOT NULL,
 role text NOT NULL CHECK(role IN ('manager','approver','editor','viewer')),
 PRIMARY KEY(group_id,user_id),
 CONSTRAINT "publishing_group_members_group_fkey" FOREIGN KEY(tenant_id,group_id) REFERENCES publishing_groups(tenant_id,id) ON DELETE CASCADE
);

-- One piece of content for one channel. Channels are never deleted while posts refer to them.
CREATE TABLE "publishing_posts" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 channel_id uuid NOT NULL,
 batch_id uuid NULL,
 client_request_id uuid NULL,
 content text NOT NULL DEFAULT '',
 link_url text NOT NULL DEFAULT '',
 -- Kind of the post's media ('' without any); reel posts a video as a Reel.
 media_kind text NOT NULL DEFAULT '' CHECK(media_kind IN ('','image','video')),
 reel boolean NOT NULL DEFAULT false,
 status text NOT NULL CHECK(status IN ('draft','pending_approval','rejected','scheduled','publishing','processing','published','failed','unknown','cancelled')),
 scheduled_at timestamptz NULL,
 version bigint NOT NULL CHECK(version>0),
 content_revision bigint NOT NULL CHECK(content_revision>0),
 approved_revision bigint NOT NULL DEFAULT 0,
 created_by varchar(255) NOT NULL,
 scheduled_by varchar(255) NOT NULL DEFAULT '',
 reviewed_by varchar(255) NOT NULL DEFAULT '',
 review_note text NOT NULL DEFAULT '',
 reviewed_at timestamptz NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 -- The latest publication attempt; only its results change the post.
 attempt_id uuid NULL,
 external_post_id text NOT NULL DEFAULT '',
 error_category text NOT NULL DEFAULT '',
 error_code text NOT NULL DEFAULT '',
 retry_count int NOT NULL DEFAULT 0,
 -- Delays an automatic retry past scheduled_at.
 retry_at timestamptz NULL,
 -- The library item this post was copied from; the flag archives that item once the post is published.
 library_item_id uuid NULL,
 archive_item boolean NOT NULL DEFAULT false,
 -- Position of the item in the bulk request that made the post; 0 otherwise.
 bulk_index int NOT NULL DEFAULT 0,
 UNIQUE(tenant_id,id),
 CHECK(status NOT IN ('pending_approval','scheduled','publishing','processing','published') OR scheduled_at IS NOT NULL)
);

CREATE INDEX "idx_publishing_posts_calendar" ON "publishing_posts" (tenant_id, scheduled_at);

CREATE INDEX "idx_publishing_posts_due" ON "publishing_posts" ((COALESCE(retry_at, scheduled_at))) WHERE status = 'scheduled';

CREATE UNIQUE INDEX "uq_publishing_posts_request" ON "publishing_posts" (tenant_id, created_by, client_request_id, channel_id, bulk_index) WHERE client_request_id IS NOT NULL;

-- Reusable content. Scheduling copies it into posts, so editing an item never changes a post. archived_at is set by
-- "archive after publish"; the item can be restored.
CREATE TABLE "publishing_library_items" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 -- Preferred channel; NULL for any.
 channel_id uuid NULL,
 title text NOT NULL DEFAULT '',
 content text NOT NULL DEFAULT '',
 link_url text NOT NULL DEFAULT '',
 media_kind text NOT NULL DEFAULT '' CHECK(media_kind IN ('','image','video')),
 reel boolean NOT NULL DEFAULT false,
 publish_count int NOT NULL DEFAULT 0,
 last_published_at timestamptz NULL,
 archived_at timestamptz NULL,
 version bigint NOT NULL CHECK(version>0),
 created_by varchar(255) NOT NULL,
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL,
 UNIQUE(tenant_id,id)
);

CREATE INDEX "idx_publishing_library_items_list" ON "publishing_library_items" (tenant_id, updated_at DESC);

CREATE TABLE "publishing_library_media" (
 tenant_id varchar(36) NOT NULL,
 item_id uuid NOT NULL,
 position int NOT NULL,
 media_id uuid NOT NULL,
 PRIMARY KEY(item_id,position),
 CONSTRAINT "publishing_library_media_item_fkey" FOREIGN KEY(tenant_id,item_id) REFERENCES publishing_library_items(tenant_id,id) ON DELETE CASCADE
);

CREATE INDEX "idx_publishing_library_media_object" ON "publishing_library_media" (tenant_id, media_id);

-- Photos of a post, in order; the objects live in the media service.
CREATE TABLE "publishing_post_media" (
 tenant_id varchar(36) NOT NULL,
 post_id uuid NOT NULL,
 position int NOT NULL,
 media_id uuid NOT NULL,
 PRIMARY KEY(post_id,position),
 CONSTRAINT "publishing_post_media_post_fkey" FOREIGN KEY(tenant_id,post_id) REFERENCES publishing_posts(tenant_id,id) ON DELETE CASCADE
);

CREATE INDEX "idx_publishing_post_media_object" ON "publishing_post_media" (tenant_id, media_id);

-- Who uploaded a publishing photo. pinned: media keeps it past retention because a post still needs it.
CREATE TABLE "publishing_uploads" (
 tenant_id varchar(36) NOT NULL,
 media_id uuid NOT NULL,
 actor_id varchar(255) NOT NULL,
 kind text NOT NULL DEFAULT 'image' CHECK(kind IN ('image','video')),
 pinned boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL,
 PRIMARY KEY(tenant_id,media_id)
);

CREATE INDEX "idx_publishing_uploads_pinned" ON "publishing_uploads" (created_at) WHERE pinned;

-- One row per publication request sent to the connector.
CREATE TABLE "publishing_attempts" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 post_id uuid NOT NULL,
 status text NOT NULL CHECK(status IN ('sent','processing','published','failed','unknown')),
 error_category text NOT NULL DEFAULT '',
 error_code text NOT NULL DEFAULT '',
 external_post_id text NOT NULL DEFAULT '',
 -- Latest moment the connector may start publishing.
 expires_at timestamptz NOT NULL,
 created_at timestamptz NOT NULL,
 completed_at timestamptz NULL,
 CONSTRAINT "publishing_attempts_post_fkey" FOREIGN KEY(tenant_id,post_id) REFERENCES publishing_posts(tenant_id,id) ON DELETE CASCADE
);

CREATE INDEX "idx_publishing_attempts_post" ON "publishing_attempts" (tenant_id, post_id);

CREATE INDEX "idx_publishing_attempts_open" ON "publishing_attempts" (expires_at) WHERE status IN ('sent','processing');

CREATE TABLE "publishing_reviews" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 post_id uuid NOT NULL,
 reviewer_id varchar(255) NOT NULL,
 decision text NOT NULL CHECK(decision IN ('approved','rejected')),
 note text NOT NULL DEFAULT '',
 revision bigint NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 CONSTRAINT "publishing_reviews_post_fkey" FOREIGN KEY(tenant_id,post_id) REFERENCES publishing_posts(tenant_id,id) ON DELETE CASCADE
);

-- Outbox of the publishing context.
CREATE TABLE "publishing_outbox" (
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
  CONSTRAINT "chk_publishing_outbox_state" CHECK ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying, 'published'::character varying, 'failed'::character varying, 'cancelled'::character varying])::text[]))
);

CREATE INDEX "idx_publishing_outbox_pending" ON "publishing_outbox" ("available_at") WHERE ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying])::text[]));

-- Read model of the core-platform channel registry, maintained from hexta.channels.events.v1 (not a foreign key). Rows
-- are upserted only when source_version is newer, so replayed or reordered events cannot roll a channel back.
CREATE TABLE "publishing_channel_refs" (
 tenant_id varchar(36) NOT NULL,
 channel_id uuid NOT NULL,
 platform text NOT NULL,
 account_id text NOT NULL,
 account_name text NOT NULL DEFAULT '',
 account_username text NOT NULL DEFAULT '',
 -- Comma-separated provider permissions of the current authorization; empty when none or unknown.
 granted_scopes text NOT NULL DEFAULT '',
 -- False once the channel is disconnected or its workspace is no longer active; posts are not dispatched to it.
 active boolean NOT NULL DEFAULT true,
 -- Status of the channel's current connection (active, paused, auth_expired, ...); empty when disconnected.
 connection_status text NOT NULL DEFAULT '',
 source_version bigint NOT NULL CHECK(source_version >= 0),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY (tenant_id, channel_id)
);
CREATE INDEX "idx_publishing_channel_refs_platform" ON "publishing_channel_refs" (tenant_id, platform) WHERE active;

-- Audit trail of publishing actions (the monolith writes the same facts to the core audit_logs table).
CREATE TABLE "publishing_audit_logs" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 user_id varchar(255) NOT NULL,
 action varchar(64) NOT NULL,
 entity_type varchar(64) NOT NULL,
 entity_id varchar(36) NOT NULL,
 after_state jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX "idx_publishing_audit_logs_entity" ON "publishing_audit_logs" (tenant_id, entity_type, entity_id, created_at DESC);

-- Messages of the consumed topics that could not be decoded, kept by content hash so a poison message never blocks a partition.
CREATE TABLE "publishing_event_quarantine" (
 identity text PRIMARY KEY,
 reason text NOT NULL,
 received_at timestamptz NOT NULL DEFAULT clock_timestamp()
);

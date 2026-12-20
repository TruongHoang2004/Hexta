-- Create "sessions" table
CREATE TABLE "sessions" (
  "id" bigserial NOT NULL,
  "user_id" text NOT NULL,
  "token" text NOT NULL,
  "provider" text NOT NULL,
  "device_info" character varying(500) NULL,
  "ip_address" character varying(45) NULL,
  "user_agent" character varying(1000) NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  "created_at" timestamptz NULL,
  "expires_at" timestamptz NOT NULL,
  "revoked_at" timestamptz NULL,
  PRIMARY KEY ("id")
);
-- Create "audit_logs" table
CREATE TABLE "audit_logs" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "user_id" character varying(255) NOT NULL,
  "action" character varying(64) NOT NULL,
  "entity_type" character varying(64) NOT NULL,
  "entity_id" character varying(36) NOT NULL,
  "source" character varying(32) NOT NULL DEFAULT 'web_form',
  "draft_id" character varying(36) NULL,
  "before_state" jsonb NULL,
  "after_state" jsonb NOT NULL,
  "ip_address" character varying(45) NULL,
  "user_agent" text NULL,
  "created_at" timestamptz NULL,
  PRIMARY KEY ("id")
);
-- Create index "idx_audit_logs_action" to table: "audit_logs"
CREATE INDEX "idx_audit_logs_action" ON "audit_logs" ("action");
-- Create index "idx_audit_logs_created_at" to table: "audit_logs"
CREATE INDEX "idx_audit_logs_created_at" ON "audit_logs" ("created_at");
-- Create index "idx_audit_logs_draft_id" to table: "audit_logs"
CREATE INDEX "idx_audit_logs_draft_id" ON "audit_logs" ("draft_id");
-- Create index "idx_audit_logs_entity_id" to table: "audit_logs"
CREATE INDEX "idx_audit_logs_entity_id" ON "audit_logs" ("entity_id");
-- Create index "idx_audit_logs_entity_type" to table: "audit_logs"
CREATE INDEX "idx_audit_logs_entity_type" ON "audit_logs" ("entity_type");
-- Create index "idx_audit_logs_source" to table: "audit_logs"
CREATE INDEX "idx_audit_logs_source" ON "audit_logs" ("source");
-- Create index "idx_audit_logs_tenant_id" to table: "audit_logs"
CREATE INDEX "idx_audit_logs_tenant_id" ON "audit_logs" ("tenant_id");
-- Create index "idx_audit_logs_user_id" to table: "audit_logs"
CREATE INDEX "idx_audit_logs_user_id" ON "audit_logs" ("user_id");
-- Create "customers" table
CREATE TABLE "customers" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "full_name" character varying(255) NOT NULL,
  "phone" character varying(32) NULL,
  "email" character varying(255) NULL,
  "address" text NULL,
  "created_at" timestamptz NULL,
  "updated_at" timestamptz NULL,
  "deleted_at" timestamptz NULL,
  PRIMARY KEY ("id")
);
-- Create index "idx_customers_deleted_at" to table: "customers"
CREATE INDEX "idx_customers_deleted_at" ON "customers" ("deleted_at");
-- Create index "idx_customers_email" to table: "customers"
CREATE INDEX "idx_customers_email" ON "customers" ("email");
-- Create index "idx_customers_full_name" to table: "customers"
CREATE INDEX "idx_customers_full_name" ON "customers" ("full_name");
-- Create index "idx_customers_phone" to table: "customers"
CREATE INDEX "idx_customers_phone" ON "customers" ("phone");
-- Create index "idx_customers_tenant_id" to table: "customers"
CREATE INDEX "idx_customers_tenant_id" ON "customers" ("tenant_id");
-- Create index "idx_customers_tenant_phone" to table: "customers"
CREATE UNIQUE INDEX "idx_customers_tenant_phone" ON "customers" ("tenant_id", "phone") WHERE (((phone)::text <> ''::text) AND (deleted_at IS NULL));
-- Create "identities" table
CREATE TABLE "identities" (
  "id" bigserial NOT NULL,
  "user_id" text NOT NULL,
  "provider" character varying(50) NOT NULL,
  "identifier" character varying(255) NOT NULL,
  "password" character varying(255) NULL,
  "created_at" timestamptz NULL,
  "updated_at" timestamptz NULL,
  PRIMARY KEY ("id")
);
-- Create index "idx_identities_provider_identifier" to table: "identities"
CREATE UNIQUE INDEX "idx_identities_provider_identifier" ON "identities" ("provider", "identifier");
-- Create index "idx_identities_user_id" to table: "identities"
CREATE INDEX "idx_identities_user_id" ON "identities" ("user_id");
-- Create "inventory_items" table
CREATE TABLE "inventory_items" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "variant_id" character varying(36) NOT NULL,
  "on_hand_qty" bigint NOT NULL DEFAULT 0,
  "reserved_qty" bigint NOT NULL DEFAULT 0,
  "available_qty" bigint NOT NULL DEFAULT 0,
  "safety_threshold" bigint NOT NULL DEFAULT 5,
  "created_at" timestamptz NULL,
  "updated_at" timestamptz NULL,
  PRIMARY KEY ("id")
);
-- Create index "idx_inventory_items_tenant_id" to table: "inventory_items"
CREATE INDEX "idx_inventory_items_tenant_id" ON "inventory_items" ("tenant_id");
-- Create index "idx_inventory_items_variant_id" to table: "inventory_items"
CREATE INDEX "idx_inventory_items_variant_id" ON "inventory_items" ("variant_id");
-- Create index "idx_inventory_tenant_variant" to table: "inventory_items"
CREATE UNIQUE INDEX "idx_inventory_tenant_variant" ON "inventory_items" ("tenant_id", "variant_id");
-- Create "ai_drafts" table
CREATE TABLE "ai_drafts" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "user_id" character varying(255) NOT NULL,
  "intent" character varying(64) NOT NULL,
  "prompt" text NOT NULL,
  "draft_payload" jsonb NOT NULL,
  "status" character varying(32) NOT NULL DEFAULT 'proposed',
  "expires_at" timestamptz NOT NULL,
  "created_at" timestamptz NULL,
  "updated_at" timestamptz NULL,
  PRIMARY KEY ("id")
);
-- Create index "idx_ai_drafts_expires_at" to table: "ai_drafts"
CREATE INDEX "idx_ai_drafts_expires_at" ON "ai_drafts" ("expires_at");
-- Create index "idx_ai_drafts_intent" to table: "ai_drafts"
CREATE INDEX "idx_ai_drafts_intent" ON "ai_drafts" ("intent");
-- Create index "idx_ai_drafts_status" to table: "ai_drafts"
CREATE INDEX "idx_ai_drafts_status" ON "ai_drafts" ("status");
-- Create index "idx_ai_drafts_tenant_id" to table: "ai_drafts"
CREATE INDEX "idx_ai_drafts_tenant_id" ON "ai_drafts" ("tenant_id");
-- Create index "idx_ai_drafts_user_id" to table: "ai_drafts"
CREATE INDEX "idx_ai_drafts_user_id" ON "ai_drafts" ("user_id");
-- Create "orders" table
CREATE TABLE "orders" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "order_number" character varying(64) NOT NULL,
  "customer_id" character varying(36) NULL,
  "employee_id" character varying(36) NULL,
  "status" character varying(32) NOT NULL DEFAULT 'draft',
  "payment_status" character varying(32) NOT NULL DEFAULT 'unpaid',
  "subtotal" numeric(15,2) NOT NULL DEFAULT 0,
  "discount" numeric(15,2) NOT NULL DEFAULT 0,
  "total_amount" numeric(15,2) NOT NULL DEFAULT 0,
  "source" character varying(32) NOT NULL DEFAULT 'web_form',
  "draft_id" character varying(36) NULL,
  "notes" text NULL,
  "created_at" timestamptz NULL,
  "updated_at" timestamptz NULL,
  "deleted_at" timestamptz NULL,
  "version" bigint NOT NULL DEFAULT 1,
  "requires_delivery" boolean NOT NULL DEFAULT false,
  "delivery_address" text NOT NULL DEFAULT '',
  -- Conversation session (messaging turn) the order was created from in Desk; NULL for orders made elsewhere.
  "messaging_turn_id" uuid NULL,
  -- The conversation thread of that session, kept on the order so the bot's order tool can find a conversation's orders
  -- without joining conversation tables (DDD plan phase 4); set with messaging_turn_id at creation.
  "messaging_thread_id" uuid NULL,
  PRIMARY KEY ("id")
);
-- Create index "idx_orders_customer_id" to table: "orders"
CREATE INDEX "idx_orders_customer_id" ON "orders" ("customer_id");
-- Create index "idx_orders_deleted_at" to table: "orders"
CREATE INDEX "idx_orders_deleted_at" ON "orders" ("deleted_at");
-- Create index "idx_orders_draft_id" to table: "orders"
CREATE INDEX "idx_orders_draft_id" ON "orders" ("draft_id");
-- Create index "idx_orders_employee_id" to table: "orders"
CREATE INDEX "idx_orders_employee_id" ON "orders" ("employee_id");
-- Create index "idx_orders_payment_status" to table: "orders"
CREATE INDEX "idx_orders_payment_status" ON "orders" ("payment_status");
-- Create index "idx_orders_source" to table: "orders"
CREATE INDEX "idx_orders_source" ON "orders" ("source");
-- Create index "idx_orders_status" to table: "orders"
CREATE INDEX "idx_orders_status" ON "orders" ("status");
-- Create index "idx_orders_tenant_created" to table: "orders"
-- Owner overview period filter: tenant equality plus a created_at range (PRD MVP 6, FR-6.4).
CREATE INDEX "idx_orders_tenant_created" ON "orders" ("tenant_id", "created_at");
-- Create index "idx_orders_tenant_id" to table: "orders"
CREATE INDEX "idx_orders_tenant_id" ON "orders" ("tenant_id");
-- Create index "idx_orders_tenant_identity" to table: "orders"
CREATE UNIQUE INDEX "idx_orders_tenant_identity" ON "orders" ("tenant_id", "id");
-- Create index "idx_orders_tenant_number" to table: "orders"
CREATE UNIQUE INDEX "idx_orders_tenant_number" ON "orders" ("tenant_id", "order_number");
-- Create "platform_operators" table
CREATE TABLE "platform_operators" (
  "user_id" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("user_id")
);
-- Create "stock_movements" table
CREATE TABLE "stock_movements" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "inventory_id" character varying(36) NOT NULL,
  "movement_type" character varying(32) NOT NULL,
  "quantity" bigint NOT NULL,
  "balance_after" bigint NOT NULL,
  "reference_type" character varying(64) NULL,
  "reference_id" character varying(36) NULL,
  "notes" text NULL,
  "created_at" timestamptz NULL,
  PRIMARY KEY ("id")
);
-- Create index "idx_stock_movements_created_at" to table: "stock_movements"
CREATE INDEX "idx_stock_movements_created_at" ON "stock_movements" ("created_at");
-- Create index "idx_stock_movements_inventory_id" to table: "stock_movements"
CREATE INDEX "idx_stock_movements_inventory_id" ON "stock_movements" ("inventory_id");
-- Create index "idx_stock_movements_movement_type" to table: "stock_movements"
CREATE INDEX "idx_stock_movements_movement_type" ON "stock_movements" ("movement_type");
-- Create index "idx_stock_movements_reference_id" to table: "stock_movements"
CREATE INDEX "idx_stock_movements_reference_id" ON "stock_movements" ("reference_id");
-- Create index "idx_stock_movements_tenant_id" to table: "stock_movements"
CREATE INDEX "idx_stock_movements_tenant_id" ON "stock_movements" ("tenant_id");
-- Create "order_items" table
CREATE TABLE "order_items" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "order_id" character varying(36) NOT NULL,
  "variant_id" character varying(36) NOT NULL,
  "quantity" bigint NOT NULL,
  "price" numeric(15,2) NOT NULL DEFAULT 0,
  "line_total" numeric(15,2) NOT NULL DEFAULT 0,
  "created_at" timestamptz NULL,
  "updated_at" timestamptz NULL,
  "price_provided" boolean NOT NULL DEFAULT false,
  PRIMARY KEY ("id"),
  CONSTRAINT "fk_orders_items_tenant" FOREIGN KEY ("tenant_id", "order_id") REFERENCES "orders" ("tenant_id", "id") ON UPDATE CASCADE ON DELETE CASCADE
);
-- Create index "idx_order_items_order_id" to table: "order_items"
CREATE INDEX "idx_order_items_order_id" ON "order_items" ("order_id");
-- Create index "idx_order_items_tenant_id" to table: "order_items"
CREATE INDEX "idx_order_items_tenant_id" ON "order_items" ("tenant_id");
-- Create index "idx_order_items_variant_id" to table: "order_items"
CREATE INDEX "idx_order_items_variant_id" ON "order_items" ("variant_id");
-- Create index "idx_order_items_case_reference" to table: "order_items"
-- Lets exception case lines reference a line together with its original quantity.
CREATE UNIQUE INDEX "idx_order_items_case_reference" ON "order_items" ("tenant_id", "order_id", "id", "quantity");
-- Create "products" table
CREATE TABLE "products" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" character varying(255) NOT NULL,
  "description" text NULL,
  "category" character varying(100) NULL,
  "status" character varying(32) NOT NULL DEFAULT 'active',
  "created_at" timestamptz NULL,
  "updated_at" timestamptz NULL,
  "deleted_at" timestamptz NULL,
  "search_vector" tsvector NULL GENERATED ALWAYS AS (to_tsvector('simple', coalesce(name, '') || ' ' || coalesce(category, '') || ' ' || coalesce(description, ''))) STORED,
  PRIMARY KEY ("id")
);
-- Create index "idx_products_category" to table: "products"
CREATE INDEX "idx_products_category" ON "products" ("category");
-- Create index "idx_products_deleted_at" to table: "products"
CREATE INDEX "idx_products_deleted_at" ON "products" ("deleted_at");
-- Create index "idx_products_name" to table: "products"
CREATE INDEX "idx_products_name" ON "products" ("name");
-- Create index "idx_products_search_vector" to table: "products"
CREATE INDEX "idx_products_search_vector" ON "products" USING gin ("search_vector");
-- Create index "idx_products_status" to table: "products"
CREATE INDEX "idx_products_status" ON "products" ("status");
-- Create index "idx_products_tenant_id" to table: "products"
CREATE INDEX "idx_products_tenant_id" ON "products" ("tenant_id");
-- Create index "idx_products_tenant_identity" to table: "products"
CREATE UNIQUE INDEX "idx_products_tenant_identity" ON "products" ("tenant_id", "id");
-- Create "product_variants" table
CREATE TABLE "product_variants" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "product_id" character varying(36) NOT NULL,
  "sku" character varying(64) NOT NULL,
  "variant_name" character varying(128) NOT NULL,
  "price" numeric(15,2) NOT NULL DEFAULT 0,
  "cost_price" numeric(15,2) NOT NULL DEFAULT 0,
  "barcode" character varying(64) NULL,
  "created_at" timestamptz NULL,
  "updated_at" timestamptz NULL,
  "deleted_at" timestamptz NULL,
  "price_provided" boolean NOT NULL DEFAULT false,
  PRIMARY KEY ("id"),
  CONSTRAINT "fk_products_variants_tenant" FOREIGN KEY ("tenant_id", "product_id") REFERENCES "products" ("tenant_id", "id") ON UPDATE CASCADE ON DELETE CASCADE
);
-- Create index "idx_product_variants_barcode" to table: "product_variants"
CREATE INDEX "idx_product_variants_barcode" ON "product_variants" ("barcode");
-- Create index "idx_product_variants_deleted_at" to table: "product_variants"
CREATE INDEX "idx_product_variants_deleted_at" ON "product_variants" ("deleted_at");
-- Create index "idx_product_variants_product_id" to table: "product_variants"
CREATE INDEX "idx_product_variants_product_id" ON "product_variants" ("product_id");
-- Create index "idx_product_variants_tenant_id" to table: "product_variants"
CREATE INDEX "idx_product_variants_tenant_id" ON "product_variants" ("tenant_id");
-- Create index "idx_variants_tenant_sku" to table: "product_variants"
CREATE UNIQUE INDEX "idx_variants_tenant_sku" ON "product_variants" ("tenant_id", "sku");
-- Create "tenants" table
CREATE TABLE "tenants" (
  "id" character varying(36) NOT NULL,
  "name" character varying(255) NOT NULL,
  "slug" character varying(255) NOT NULL,
  "plan" character varying(50) NOT NULL DEFAULT 'free',
  "status" character varying(50) NOT NULL DEFAULT 'active',
  "owner_id" character varying(255) NOT NULL,
  "created_at" timestamptz NULL,
  "updated_at" timestamptz NULL,
  PRIMARY KEY ("id")
);
-- Create index "idx_tenants_owner_id" to table: "tenants"
CREATE INDEX "idx_tenants_owner_id" ON "tenants" ("owner_id");
-- Create index "idx_tenants_slug" to table: "tenants"
CREATE UNIQUE INDEX "idx_tenants_slug" ON "tenants" ("slug");
-- Create "tenant_invitations" table
CREATE TABLE "tenant_invitations" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "email" character varying(255) NOT NULL,
  "role" character varying(50) NOT NULL DEFAULT 'member',
  "invited_by" character varying(255) NOT NULL,
  "token_hash" character varying(64) NOT NULL,
  "status" character varying(20) NOT NULL DEFAULT 'pending',
  "expires_at" timestamptz NOT NULL,
  "accepted_by" character varying(255) NOT NULL DEFAULT '',
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "tenant_invitations_token_hash_key" UNIQUE ("token_hash"),
  CONSTRAINT "tenant_invitations_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "tenant_invitations_role_check" CHECK ((role)::text = 'member'::text),
  CONSTRAINT "tenant_invitations_status_check" CHECK ((status)::text = ANY ((ARRAY['pending'::character varying, 'accepted'::character varying, 'declined'::character varying, 'revoked'::character varying])::text[]))
);
-- Create index "idx_tenant_invitations_tenant_id" to table: "tenant_invitations"
CREATE INDEX "idx_tenant_invitations_tenant_id" ON "tenant_invitations" ("tenant_id");
-- Create index "idx_tenant_pending_invitation_email" to table: "tenant_invitations"
CREATE UNIQUE INDEX "idx_tenant_pending_invitation_email" ON "tenant_invitations" ("tenant_id", "email") WHERE ((status)::text = 'pending'::text);
-- Create "tenant_members" table
CREATE TABLE "tenant_members" (
  "id" bigserial NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "user_id" character varying(255) NOT NULL,
  "role" character varying(50) NOT NULL DEFAULT 'member',
  "created_at" timestamptz NULL,
  "updated_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "fk_tenants_members" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE CASCADE ON DELETE CASCADE
);
-- Create index "idx_tenant_members_tenant_id" to table: "tenant_members"
CREATE INDEX "idx_tenant_members_tenant_id" ON "tenant_members" ("tenant_id");
-- Create index "idx_tenant_members_user_id" to table: "tenant_members"
CREATE INDEX "idx_tenant_members_user_id" ON "tenant_members" ("user_id");
-- Create index "idx_tenant_user" to table: "tenant_members"
CREATE UNIQUE INDEX "idx_tenant_user" ON "tenant_members" ("tenant_id", "user_id");
-- Create "tenant_registration_requests" table
CREATE TABLE "tenant_registration_requests" (
  "id" character varying(36) NOT NULL,
  "applicant_id" character varying(255) NOT NULL,
  "name" character varying(100) NOT NULL,
  "slug" character varying(100) NOT NULL,
  "status" character varying(20) NOT NULL DEFAULT 'pending',
  "tenant_id" character varying(36) NULL,
  "reviewed_by" character varying(255) NOT NULL DEFAULT '',
  "review_reason" text NOT NULL DEFAULT '',
  "reviewed_at" timestamptz NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "tenant_registration_requests_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "tenant_registration_requests_status_check" CHECK ((status)::text = ANY ((ARRAY['pending'::character varying, 'approved'::character varying, 'rejected'::character varying])::text[]))
);
-- Create index "idx_tenant_registration_active_slug" to table: "tenant_registration_requests"
CREATE UNIQUE INDEX "idx_tenant_registration_active_slug" ON "tenant_registration_requests" ("slug") WHERE ((status)::text <> 'rejected'::text);
-- Create index "idx_tenant_registration_requests_applicant_id" to table: "tenant_registration_requests"
CREATE INDEX "idx_tenant_registration_requests_applicant_id" ON "tenant_registration_requests" ("applicant_id");
-- Create index "idx_tenant_registration_requests_status" to table: "tenant_registration_requests"
CREATE INDEX "idx_tenant_registration_requests_status" ON "tenant_registration_requests" ("status");
-- Create "workflow_definitions" table
CREATE TABLE "workflow_definitions" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" character varying(120) NOT NULL,
  "version" bigint NOT NULL,
  "create_hash" character varying(64) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "workflow_definitions_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "workflow_definitions_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "workflow_definitions_version_check" CHECK (version >= 0)
);
-- Create index "idx_workflow_definitions_tenant_id" to table: "workflow_definitions"
CREATE INDEX "idx_workflow_definitions_tenant_id" ON "workflow_definitions" ("tenant_id");
-- Create "workflow_versions" table
CREATE TABLE "workflow_versions" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "definition_id" character varying(36) NOT NULL,
  "number" bigint NOT NULL,
  "name" character varying(120) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "idx_workflow_version_number" UNIQUE ("tenant_id", "definition_id", "number"),
  CONSTRAINT "workflow_versions_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "workflow_versions_tenant_id_definition_id_fkey" FOREIGN KEY ("tenant_id", "definition_id") REFERENCES "workflow_definitions" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "workflow_versions_number_check" CHECK (number > 0)
);
-- Create "workflow_steps" table
CREATE TABLE "workflow_steps" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "workflow_version_id" character varying(36) NOT NULL,
  "ordinal" integer NOT NULL,
  "name" character varying(120) NOT NULL,
  "handoff_mode" character varying(16) NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "idx_workflow_step_ordinal" UNIQUE ("workflow_version_id", "ordinal"),
  CONSTRAINT "workflow_steps_tenant_id_workflow_version_id_ordinal_key" UNIQUE ("tenant_id", "workflow_version_id", "ordinal"),
  CONSTRAINT "workflow_steps_tenant_id_workflow_version_id_fkey" FOREIGN KEY ("tenant_id", "workflow_version_id") REFERENCES "workflow_versions" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "workflow_steps_handoff_mode_check" CHECK ((handoff_mode)::text = ANY (ARRAY[('direct'::character varying)::text, ('acceptance'::character varying)::text])),
  CONSTRAINT "workflow_steps_ordinal_check" CHECK ((ordinal >= 0) AND (ordinal < 30))
);
-- Create "work_items" table
CREATE TABLE "work_items" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "order_id" character varying(36) NOT NULL,
  "workflow_version_id" character varying(36) NOT NULL,
  "current_step" integer NOT NULL,
  "responsible_id" character varying(255) NULL,
  "recipient_id" character varying(255) NULL,
  "state" character varying(16) NOT NULL,
  "version" bigint NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "request_key" character varying(36) NOT NULL,
  "create_hash" character varying(64) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "idx_work_create_key" UNIQUE ("tenant_id", "created_by", "request_key"),
  CONSTRAINT "work_items_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "work_items_tenant_id_fkey" FOREIGN KEY ("tenant_id") REFERENCES "tenants" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "work_items_tenant_id_order_id_fkey" FOREIGN KEY ("tenant_id", "order_id") REFERENCES "orders" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "work_items_tenant_id_workflow_version_id_current_step_fkey" FOREIGN KEY ("tenant_id", "workflow_version_id", "current_step") REFERENCES "workflow_steps" ("tenant_id", "workflow_version_id", "ordinal") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "work_items_tenant_id_workflow_version_id_fkey" FOREIGN KEY ("tenant_id", "workflow_version_id") REFERENCES "workflow_versions" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "work_items_check" CHECK ((((state)::text = 'waiting'::text) AND (responsible_id IS NOT NULL) AND (recipient_id IS NOT NULL) AND ((recipient_id)::text <> (responsible_id)::text)) OR (((state)::text <> 'waiting'::text) AND (recipient_id IS NULL))),
  CONSTRAINT "work_items_check1" CHECK (((state)::text <> 'completed'::text) OR (responsible_id IS NOT NULL)),
  CONSTRAINT "work_items_state_check" CHECK ((state)::text = ANY (ARRAY[('active'::character varying)::text, ('waiting'::character varying)::text, ('completed'::character varying)::text])),
  CONSTRAINT "work_items_version_check" CHECK (version > 0)
);
-- Create index "idx_work_items_tenant_created" to table: "work_items"
CREATE INDEX "idx_work_items_tenant_created" ON "work_items" ("tenant_id", "created_at" DESC, "id");
-- Create "work_events" table
CREATE TABLE "work_events" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "work_item_id" character varying(36) NOT NULL,
  "version" bigint NOT NULL,
  "actor_id" character varying(255) NOT NULL,
  "action" character varying(32) NOT NULL,
  "from_responsible_id" character varying(255) NULL,
  "responsible_id" character varying(255) NULL,
  "recipient_id" character varying(255) NULL,
  "from_step" integer NOT NULL,
  "current_step" integer NOT NULL,
  "state" character varying(16) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "idx_work_event_version" UNIQUE ("work_item_id", "version"),
  CONSTRAINT "work_events_tenant_id_work_item_id_fkey" FOREIGN KEY ("tenant_id", "work_item_id") REFERENCES "work_items" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "work_events_action_check" CHECK ((action)::text = ANY (ARRAY[('created'::character varying)::text, ('handoff'::character varying)::text, ('accept'::character varying)::text, ('assign'::character varying)::text, ('complete'::character varying)::text])),
  CONSTRAINT "work_events_state_check" CHECK ((state)::text = ANY (ARRAY[('active'::character varying)::text, ('waiting'::character varying)::text, ('completed'::character varying)::text])),
  CONSTRAINT "work_events_version_check" CHECK (version > 0)
);

-- Simulator messaging aggregate. Real channel bindings are a separate delivery.
CREATE TABLE "messaging_threads" (
 "id" uuid NOT NULL PRIMARY KEY,
 "tenant_id" character varying(36) NOT NULL,
 "external_key" character varying(120) NOT NULL,
 "display_name" character varying(120) NOT NULL,
 "created_at" timestamptz NOT NULL,
 "updated_at" timestamptz NOT NULL,
 -- Real-channel binding used for outbound delivery; NULL for simulator threads.
 "connection_id" uuid NULL,
 "recipient_id" text NULL CHECK (char_length("recipient_id") BETWEEN 1 AND 255),
 -- Customer avatar object owned by the media service (hexta_media); NULL until one is ingested.
 "avatar_media_id" uuid NULL,
 UNIQUE ("tenant_id", "id"),
 UNIQUE ("tenant_id", "external_key"),
 CHECK (("connection_id" IS NULL) = ("recipient_id" IS NULL))
);
CREATE INDEX "idx_messaging_threads_list" ON "messaging_threads" ("tenant_id", "id" DESC);
CREATE TABLE "messaging_turns" (
 "id" uuid NOT NULL PRIMARY KEY,
 "tenant_id" character varying(36) NOT NULL,
 "thread_id" uuid NOT NULL,
 "lifecycle" character varying(16) NOT NULL CHECK ("lifecycle" IN ('open', 'closed')),
 "assignee_id" character varying(255) NULL,
 "control" character varying(16) NOT NULL CHECK ("control" IN ('system', 'sales')),
 "needs_human" boolean NOT NULL DEFAULT false,
 "context_revision" bigint NOT NULL CHECK ("context_revision" > 0),
 "control_generation" bigint NOT NULL CHECK ("control_generation" > 0),
 "version" bigint NOT NULL CHECK ("version" > 0),
 "last_activity_at" timestamptz NOT NULL,
 -- Handoff reason that raised needs_human; NULL when the flag was set without one (new turn, owner unassignment).
-- bot_off: a customer wrote on a bot-handled turn after the owner turned the bot off.
 "needs_human_reason" character varying(32) NULL CHECK ("needs_human_reason" IN ('customer_requested_staff', 'insufficient_information', 'ai_error', 'business_review', 'staff_handoff', 'bot_off')),
 -- What the customer wants, as the bot's router read it (tenant bot customization P2, owner decision B1); a label only,
 -- written by the bot's send action without changing the turn version. NULL until a bot run reported one.
 "customer_intent" character varying(16) NULL CHECK ("customer_intent" IN ('purchase', 'after_sales', 'information')),
 -- Set when the turn closes (24-hour inactivity expiry or manual close); a closed turn is never reopened.
 "closed_at" timestamptz NULL,
 -- A bot-handled turn whose live bot proposal waits for staff review (suggest safety): it counts as waiting for
 -- staff and does not expire. Cleared when the proposal is sent, discarded or superseded, and on every control change.
 "review_pending" boolean NOT NULL DEFAULT false,
 -- Conversation sessions (a session is a turn): how it closed, who closed it manually, its outcome and note.
 -- Turns closed before close_cause existed were all expired (20261126900100 backfill).
 "close_cause" character varying(16) NULL CHECK ("close_cause" IN ('expired', 'closed_manually')),
 "closed_by" character varying(255) NULL,
 "outcome" character varying(32) NULL CHECK ("outcome" IN ('order_placed', 'consulted', 'price_inquiry', 'complaint', 'no_response', 'other')),
 "note" text NULL CHECK (char_length("note") <= 1000),
 -- Last staff member assigned to the turn; kept after return-to-bot/unassignment so a closed session has a handler.
 "last_handler_id" character varying(255) NULL,
 -- Agent-model assignment (agent conversation migration P3), derived from control/assignee_id/needs_human on every
 -- turn write (repository turnAssignmentColumns). Nothing reads it yet. Open turn: the default bot agent while the bot
 -- handles it, the assigned member's human agent while staff holds it, else NULL (in the team queue); team_id is the
 -- default Sales team unless the bot handles it. Closed turn: the agent of last_handler_id, no team. inbox_id is the
 -- inbox holding the thread's connection, else the tenant's default inbox. Foreign keys follow the agents tables below.
 "assignee_agent_id" uuid NULL,
 "team_id" uuid NULL,
 "inbox_id" uuid NULL,
 CONSTRAINT "messaging_turns_closed_at_check" CHECK (("lifecycle" = 'closed') = ("closed_at" IS NOT NULL)),
 CONSTRAINT "messaging_turns_review_pending_check" CHECK (NOT "review_pending" OR ("lifecycle" = 'open' AND "control" = 'system' AND "assignee_id" IS NULL AND NOT "needs_human")),
 CONSTRAINT "messaging_turns_close_lifecycle_check" CHECK (("lifecycle" = 'closed') = ("close_cause" IS NOT NULL)),
 CONSTRAINT "messaging_turns_manual_close_check" CHECK ("close_cause" IS DISTINCT FROM 'closed_manually' OR ("closed_by" IS NOT NULL AND "outcome" IS NOT NULL)),
 UNIQUE ("tenant_id", "id"),
 UNIQUE ("tenant_id", "thread_id", "id"),
 FOREIGN KEY ("tenant_id", "thread_id") REFERENCES "messaging_threads" ("tenant_id", "id")
);
CREATE UNIQUE INDEX "idx_messaging_one_open_turn" ON "messaging_turns" ("tenant_id", "thread_id") WHERE "lifecycle" = 'open';
CREATE INDEX "idx_messaging_turn_assignment" ON "messaging_turns" ("tenant_id", "assignee_id", "thread_id") WHERE "lifecycle" = 'open';
-- Turn expiry scan: open turns that are not flagged for a person, oldest activity first. The scan also skips turns
-- whose bot proposal waits for review (review_pending); the predicate still covers it.
CREATE INDEX "idx_messaging_turn_expiry" ON "messaging_turns" ("last_activity_at") WHERE "lifecycle" = 'open' AND "needs_human" = false;
-- Orders linked to a conversation session; the composite key keeps the link inside the tenant.
CREATE INDEX "idx_orders_messaging_turn" ON "orders" ("tenant_id", "messaging_turn_id") WHERE "messaging_turn_id" IS NOT NULL;
CREATE INDEX "idx_orders_messaging_thread" ON "orders" ("tenant_id", "messaging_thread_id") WHERE "messaging_thread_id" IS NOT NULL;
-- Conversation read model (CQRS). Projected from messaging.conversation.changed events; never written by commands.
-- One row per thread with its latest turn (open, or the most recently closed). Rebuildable from messaging_threads and messaging_turns.
CREATE TABLE "messaging_conversation_views" (
 "tenant_id" character varying(36) NOT NULL,
 "thread_id" uuid NOT NULL,
 "external_key" character varying(120) NOT NULL,
 "display_name" character varying(120) NOT NULL,
 "thread_created_at" timestamptz NOT NULL,
 "thread_updated_at" timestamptz NOT NULL,
 "connection_id" uuid NULL,
 "recipient_id" text NULL,
 "turn_id" uuid NOT NULL,
 "lifecycle" character varying(16) NOT NULL CHECK ("lifecycle" IN ('open', 'closed')),
 "control" character varying(16) NOT NULL CHECK ("control" IN ('system', 'sales')),
 "assignee_id" character varying(255) NULL,
 "needs_human" boolean NOT NULL DEFAULT false,
 "context_revision" bigint NOT NULL,
 "control_generation" bigint NOT NULL,
 "turn_version" bigint NOT NULL,
 "last_activity_at" timestamptz NOT NULL,
 "needs_human_reason" character varying(32) NULL,
 "review_pending" boolean NOT NULL DEFAULT false,
 "closed_at" timestamptz NULL,
 "close_cause" character varying(16) NULL,
 "outcome" character varying(32) NULL,
 "avatar_media_id" uuid NULL,
 PRIMARY KEY ("tenant_id", "thread_id")
);
CREATE INDEX "idx_messaging_conversation_views_list" ON "messaging_conversation_views" ("tenant_id", "thread_id" DESC);
CREATE INDEX "idx_messaging_conversation_views_assignee" ON "messaging_conversation_views" ("tenant_id", "assignee_id", "thread_id" DESC);
-- Desk waiting-for-staff count and filter: unassigned staff-control turns plus bot turns whose proposal waits for review.
CREATE INDEX "idx_messaging_conversation_views_waiting" ON "messaging_conversation_views" ("tenant_id", "thread_id" DESC) WHERE "lifecycle" = 'open' AND "assignee_id" IS NULL AND ("control" = 'sales' OR "review_pending");
CREATE TABLE "messaging_messages" (
 "id" uuid NOT NULL PRIMARY KEY,
 "tenant_id" character varying(36) NOT NULL,
 "thread_id" uuid NOT NULL,
 "turn_id" uuid NOT NULL,
 "direction" character varying(16) NOT NULL CHECK ("direction" IN ('inbound', 'outbound')),
 "actor_id" character varying(255) NOT NULL,
 "body" text NOT NULL CHECK (char_length("body") <= 4000),
 "request_key" uuid NOT NULL,
 "request_hash" character varying(64) NOT NULL,
 -- channel: a real outbound provider message whose progress is tracked by delivery_status. draft: a reply waiting for
 -- review (draft_state); it was never sent and is not part of the conversation history.
 "status" character varying(16) NOT NULL CHECK ("status" IN ('simulated', 'received', 'channel', 'draft')),
 "created_at" timestamptz NOT NULL,
 -- media: attachments stored by the media service (messaging_message_attachments); placeholder_meta still lists every kind.
 "content_type" text NOT NULL DEFAULT 'text' CHECK ("content_type" IN ('text', 'unsupported_media', 'media')),
 "placeholder_meta" jsonb NULL,
 "delivery_status" text NOT NULL DEFAULT 'received' CHECK ("delivery_status" IN ('received', 'sending', 'sent', 'failed', 'unknown')),
 "delivery_error_reason" text NULL,
 -- Drafts (agent conversation migration P6). author_agent_id is the agent that wrote an outbound message (NULL for
 -- customer messages and for a member without an agent); foreign key below the agents table. draft_state is none
 -- for every conversation message; a draft (status draft) is pending until approved (the reply is sent as a new
 -- message) or rejected (discarded or superseded). cited_source_ids are the knowledge sources of a bot draft.
 "author_agent_id" uuid NULL,
 "draft_state" character varying(16) NOT NULL DEFAULT 'none' CHECK ("draft_state" IN ('none', 'pending', 'approved', 'rejected')),
 "cited_source_ids" jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof("cited_source_ids") = 'array' AND jsonb_array_length("cited_source_ids") <= 20),
 CONSTRAINT "messaging_messages_draft_check" CHECK (("status" = 'draft') = ("draft_state" <> 'none')),
 CONSTRAINT "messaging_messages_body_content_check" CHECK ("content_type" IN ('unsupported_media', 'media') OR char_length("body") >= 1),
 UNIQUE ("tenant_id", "id"),
 UNIQUE ("tenant_id", "request_key"),
 FOREIGN KEY ("tenant_id", "thread_id", "turn_id") REFERENCES "messaging_turns" ("tenant_id", "thread_id", "id")
);
CREATE INDEX "idx_messaging_messages_history" ON "messaging_messages" ("tenant_id", "thread_id", "id" DESC);
-- Session list: message count and first message of each turn.
CREATE INDEX "idx_messaging_messages_turn" ON "messaging_messages" ("tenant_id", "turn_id", "id");
-- At most one pending draft per turn (P6): a newer customer message or regenerate rejects the older one.
CREATE UNIQUE INDEX "idx_messaging_messages_one_pending_draft" ON "messaging_messages" ("tenant_id", "turn_id") WHERE "draft_state" = 'pending';
-- Attachments of a media message, in the order the customer sent them. media_id names an object in the media
-- service's own database (hexta_media), so it has no foreign key; the API reads its status and URLs over gRPC.
CREATE TABLE "messaging_message_attachments" (
 "tenant_id" character varying(36) NOT NULL,
 "message_id" uuid NOT NULL,
 "position" smallint NOT NULL CHECK ("position" BETWEEN 0 AND 9),
 "media_id" uuid NOT NULL,
 "kind" character varying(16) NOT NULL CHECK ("kind" IN ('image', 'video', 'file')),
 "created_at" timestamptz NOT NULL,
 PRIMARY KEY ("tenant_id", "message_id", "position"),
 FOREIGN KEY ("tenant_id", "message_id") REFERENCES "messaging_messages" ("tenant_id", "id") ON DELETE CASCADE
);
CREATE INDEX "idx_messaging_message_attachments_media" ON "messaging_message_attachments" ("tenant_id", "media_id");
-- Staff uploads: binds a media service upload to the member who created it and the turn it was created for, so only
-- that member can complete it, read its status and send it on that turn. media_id names an object in hexta_media.
CREATE TABLE "messaging_uploads" (
 "tenant_id" character varying(36) NOT NULL,
 "media_id" uuid NOT NULL,
 "turn_id" uuid NOT NULL,
 "actor_id" character varying(255) NOT NULL,
 "kind" character varying(16) NOT NULL CHECK ("kind" IN ('image', 'video', 'file')),
 "created_at" timestamptz NOT NULL,
 PRIMARY KEY ("tenant_id", "media_id"),
 FOREIGN KEY ("tenant_id", "turn_id") REFERENCES "messaging_turns" ("tenant_id", "id")
);

-- API-owned authority mirror: provisioned by trusted API operator tooling only.
-- One Page belongs to at most one tenant while not disconnected; disconnected rows are retained for history/FKs.
-- One platform account of a tenant; id is events.ChannelID, so it survives disconnect and reconnect.
CREATE TABLE "channels" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL REFERENCES tenants(id),
 platform text NOT NULL,
 account_id text NOT NULL,
 account_name text NOT NULL DEFAULT '',
 account_username text NOT NULL DEFAULT '',
 -- Comma-separated provider permissions of the current authorization; empty when none or unknown.
 granted_scopes text NOT NULL DEFAULT '',
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(tenant_id,id),
 UNIQUE(tenant_id,platform,account_id)
);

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

CREATE TABLE "messaging_connections" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 version bigint NOT NULL CHECK(version>0),
 platform text NOT NULL,
 account_id text NOT NULL,
 enabled boolean NOT NULL,
 account_name text NOT NULL DEFAULT '',
 -- Telegram @bot_username; empty for Facebook.
 account_username text NOT NULL DEFAULT '',
 status text NOT NULL DEFAULT 'active' CHECK(status IN ('active','paused','disconnected','auth_expired')),
 last_error_code text NULL,
 last_error_message text NULL,
 updated_at timestamptz NOT NULL DEFAULT now(),
 -- NULL only for rows written before channels existed.
 channel_id uuid NULL,
 UNIQUE(tenant_id,id)
);
CREATE UNIQUE INDEX "uq_messaging_connections_active_page" ON "messaging_connections" (platform, account_id) WHERE status <> 'disconnected';
CREATE INDEX "idx_messaging_connections_tenant" ON "messaging_connections" (tenant_id, platform);
ALTER TABLE "messaging_threads" ADD CONSTRAINT "messaging_threads_connection_fkey" FOREIGN KEY ("tenant_id", "connection_id") REFERENCES "messaging_connections" ("tenant_id", "id");

-- Single-use OAuth CSRF state bound to the initiating owner; only a hash of the browser-held state is stored.
CREATE TABLE "channel_oauth_states" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL REFERENCES tenants(id),
 actor_id varchar(255) NOT NULL,
 platform text NOT NULL,
 state_hash varchar(64) NOT NULL UNIQUE,
 redirect_uri text NOT NULL,
 expires_at timestamptz NOT NULL,
 consumed_at timestamptz NULL,
 oauth_session_id text NULL,
 oauth_session_expires_at timestamptz NULL,
 pages jsonb NULL,
 created_at timestamptz NOT NULL
);
CREATE INDEX "idx_channel_oauth_states_session" ON "channel_oauth_states" (tenant_id, oauth_session_id) WHERE oauth_session_id IS NOT NULL;

-- Authorized outbound delivery intents; each attempt is executed at most once by the connector.
CREATE TABLE "outbound_intents" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 connection_id uuid NOT NULL,
 message_id uuid NOT NULL,
 client_message_id text NOT NULL,
 request_hash varchar(64) NOT NULL,
 recipient_id text NOT NULL,
 status text NOT NULL CHECK(status IN ('pending','sent','failed','unknown','cancelled')),
 error_category text NULL,
 error_code text NULL,
 created_at timestamptz NOT NULL,
 updated_at timestamptz NOT NULL,
 UNIQUE(tenant_id,id),
 UNIQUE(tenant_id,client_message_id),
 FOREIGN KEY(tenant_id,connection_id) REFERENCES messaging_connections(tenant_id,id),
 FOREIGN KEY(tenant_id,message_id) REFERENCES messaging_messages(tenant_id,id)
);
CREATE INDEX "idx_outbound_intents_pending" ON "outbound_intents" (connection_id) WHERE status = 'pending';
CREATE TABLE "outbound_attempts" (
 id uuid PRIMARY KEY,
 tenant_id varchar(36) NOT NULL,
 intent_id uuid NOT NULL,
 connection_version bigint NOT NULL CHECK(connection_version>0),
 status text NOT NULL CHECK(status IN ('pending','sent','failed','unknown','cancelled')),
 provider_message_id text NULL,
 created_at timestamptz NOT NULL,
 completed_at timestamptz NULL,
 FOREIGN KEY(tenant_id,intent_id) REFERENCES outbound_intents(tenant_id,id)
);
CREATE INDEX "idx_outbound_attempts_intent" ON "outbound_attempts" (tenant_id, intent_id);
CREATE TABLE "messaging_ingress" (
 identity text PRIMARY KEY,
 event_id uuid NOT NULL,
 tenant_id varchar(36) NOT NULL,
 connection_id uuid NOT NULL,
 message_id text NOT NULL,
 external_conversation_key text NOT NULL,
 source_identity text NOT NULL,
 source_revision text NOT NULL,
 reply_to text NOT NULL,
 source_timestamp timestamptz NOT NULL,
 acquisition text NOT NULL,
 purpose text NOT NULL,
 received_at timestamptz NOT NULL,
 outcome text NOT NULL,
 FOREIGN KEY(tenant_id,connection_id) REFERENCES messaging_connections(tenant_id,id)
);

CREATE TABLE "messaging_ingress_quarantine" (
 identity text PRIMARY KEY,
 reason text NOT NULL,
 received_at timestamptz NOT NULL
);
-- Create "domain_events" table
CREATE TABLE "domain_events" (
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
  CONSTRAINT "chk_domain_events_state" CHECK ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying, 'published'::character varying, 'failed'::character varying, 'cancelled'::character varying])::text[]))
);
-- Create index "idx_domain_events_pending" to table: "domain_events"
CREATE INDEX "idx_domain_events_pending" ON "domain_events" ("available_at") WHERE ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying])::text[]));
-- Per-context transactional outboxes (DDD separation plan 2.2). Each bounded context owns one and its own relay drains
-- it; domain_events above is the legacy shared outbox, no longer written, kept until a contract migration drops it.
-- Outbox of the core-platform context.
CREATE TABLE "core_outbox" (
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
  CONSTRAINT "chk_core_outbox_state" CHECK ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying, 'published'::character varying, 'failed'::character varying, 'cancelled'::character varying])::text[]))
);
CREATE INDEX "idx_core_outbox_pending" ON "core_outbox" ("available_at") WHERE ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying])::text[]));
-- Outbox of the conversation context.
CREATE TABLE "conversation_outbox" (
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
  CONSTRAINT "chk_conversation_outbox_state" CHECK ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying, 'published'::character varying, 'failed'::character varying, 'cancelled'::character varying])::text[]))
);
CREATE INDEX "idx_conversation_outbox_pending" ON "conversation_outbox" ("available_at") WHERE ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying])::text[]));
-- Outbox of the bot runtime context.
CREATE TABLE "bot_outbox" (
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
  CONSTRAINT "chk_bot_outbox_state" CHECK ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying, 'published'::character varying, 'failed'::character varying, 'cancelled'::character varying])::text[]))
);
CREATE INDEX "idx_bot_outbox_pending" ON "bot_outbox" ("available_at") WHERE ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying])::text[]));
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
-- Bot reply scripts (MVP 5). A script has at most one active version pointer; versions are never deleted so
-- proposals can keep their source version. A version's content is frozen from its first activation (published_at).
CREATE TABLE "scripts" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" character varying(120) NOT NULL,
  "status" character varying(16) NOT NULL,
  "active_version_id" character varying(36) NULL,
  "version" bigint NOT NULL,
  "create_hash" character varying(64) NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "archived_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "scripts_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "scripts_status_check" CHECK ((status)::text = ANY ((ARRAY['inactive'::character varying, 'active'::character varying, 'archived'::character varying])::text[])),
  CONSTRAINT "scripts_active_pointer_check" CHECK (((status)::text = 'active'::text) = (active_version_id IS NOT NULL)),
  CONSTRAINT "scripts_archived_check" CHECK (((status)::text = 'archived'::text) = (archived_at IS NOT NULL)),
  CONSTRAINT "scripts_version_check" CHECK (version > 0)
);
-- Create index "idx_scripts_tenant_updated" to table: "scripts"
CREATE INDEX "idx_scripts_tenant_updated" ON "scripts" ("tenant_id", "updated_at" DESC, "id");
-- Create "script_versions" table
CREATE TABLE "script_versions" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "script_id" character varying(36) NOT NULL,
  "number" bigint NOT NULL,
  "triggers" jsonb NOT NULL,
  "answer" text NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  "published_at" timestamptz NULL,
  "published_by" character varying(255) NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "script_versions_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "script_versions_tenant_id_script_id_id_key" UNIQUE ("tenant_id", "script_id", "id"),
  CONSTRAINT "idx_script_version_number" UNIQUE ("tenant_id", "script_id", "number"),
  CONSTRAINT "script_versions_tenant_id_script_id_fkey" FOREIGN KEY ("tenant_id", "script_id") REFERENCES "scripts" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "script_versions_number_check" CHECK (number > 0),
  CONSTRAINT "script_versions_triggers_check" CHECK (jsonb_typeof(triggers) = 'array'::text),
  CONSTRAINT "script_versions_answer_check" CHECK ((char_length(answer) >= 1) AND (char_length(answer) <= 2000)),
  CONSTRAINT "script_versions_published_check" CHECK ((published_at IS NULL) = (published_by IS NULL))
);
-- At most one unpublished draft per script.
CREATE UNIQUE INDEX "idx_script_versions_one_draft" ON "script_versions" ("tenant_id", "script_id") WHERE (published_at IS NULL);
-- The active pointer must name a version of the same script in the same tenant.
ALTER TABLE "scripts" ADD CONSTRAINT "scripts_active_version_fkey" FOREIGN KEY ("tenant_id", "id", "active_version_id") REFERENCES "script_versions" ("tenant_id", "script_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
-- Per-member delegated script permissions; the tenant owner implicitly holds all four and has no row. Removing a
-- membership removes its grants.
CREATE TABLE "script_member_permissions" (
  "tenant_id" character varying(36) NOT NULL,
  "user_id" character varying(255) NOT NULL,
  "can_create" boolean NOT NULL DEFAULT false,
  "can_edit" boolean NOT NULL DEFAULT false,
  "can_activate" boolean NOT NULL DEFAULT false,
  "can_archive" boolean NOT NULL DEFAULT false,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("tenant_id", "user_id"),
  CONSTRAINT "script_member_permissions_version_check" CHECK (version > 0)
);
-- Order exception cases (MVP 6). At most one case per order; the original order and its lines are never modified.
-- No refund, payment or stock movement is attached to a case.
CREATE TABLE "order_cases" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "order_id" character varying(36) NOT NULL,
  "case_type" character varying(16) NOT NULL,
  "status" character varying(16) NOT NULL,
  "handler_id" character varying(255) NOT NULL,
  "opened_by" character varying(255) NOT NULL,
  "progress_note" text NOT NULL DEFAULT '',
  "finalized_by" character varying(255) NULL,
  "finalized_at" timestamptz NULL,
  "version" bigint NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "order_cases_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "order_cases_tenant_id_id_order_id_key" UNIQUE ("tenant_id", "id", "order_id"),
  CONSTRAINT "order_cases_tenant_id_order_id_key" UNIQUE ("tenant_id", "order_id"),
  CONSTRAINT "order_cases_tenant_id_order_id_fkey" FOREIGN KEY ("tenant_id", "order_id") REFERENCES "orders" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "order_cases_case_type_check" CHECK ((case_type)::text = ANY ((ARRAY['cancellation'::character varying, 'return'::character varying])::text[])),
  CONSTRAINT "order_cases_status_check" CHECK ((status)::text = ANY ((ARRAY['open'::character varying, 'sent_back'::character varying, 'finalized'::character varying])::text[])),
  CONSTRAINT "order_cases_finalized_check" CHECK (((status)::text = 'finalized'::text) = ((finalized_by IS NOT NULL) AND (finalized_at IS NOT NULL))),
  CONSTRAINT "order_cases_version_check" CHECK (version > 0)
);
-- Current return lines of a case. The composite foreign key pins each line to a line of the same order and its
-- original quantity, so the check below bounds the returned quantity in the database as well as in the service.
CREATE TABLE "order_case_lines" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "case_id" character varying(36) NOT NULL,
  "order_id" character varying(36) NOT NULL,
  "order_item_id" character varying(36) NOT NULL,
  "original_quantity" bigint NOT NULL,
  "quantity" bigint NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "order_case_lines_case_id_order_item_id_key" UNIQUE ("case_id", "order_item_id"),
  CONSTRAINT "order_case_lines_case_fkey" FOREIGN KEY ("tenant_id", "case_id", "order_id") REFERENCES "order_cases" ("tenant_id", "id", "order_id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "order_case_lines_item_fkey" FOREIGN KEY ("tenant_id", "order_id", "order_item_id", "original_quantity") REFERENCES "order_items" ("tenant_id", "order_id", "id", "quantity") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "order_case_lines_quantity_check" CHECK ((quantity > 0) AND (quantity <= original_quantity))
);
-- Append-only case history: one row per case version. The application only inserts rows.
CREATE TABLE "order_case_events" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "case_id" character varying(36) NOT NULL,
  "version" bigint NOT NULL,
  "actor_id" character varying(255) NOT NULL,
  "action" character varying(16) NOT NULL,
  "status" character varying(16) NOT NULL,
  "note" text NOT NULL DEFAULT '',
  "lines" jsonb NOT NULL DEFAULT '[]',
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "order_case_events_case_id_version_key" UNIQUE ("case_id", "version"),
  CONSTRAINT "order_case_events_case_fkey" FOREIGN KEY ("tenant_id", "case_id") REFERENCES "order_cases" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "order_case_events_action_check" CHECK ((action)::text = ANY ((ARRAY['opened'::character varying, 'updated'::character varying, 'sent_back'::character varying, 'finalized'::character varying])::text[])),
  CONSTRAINT "order_case_events_status_check" CHECK ((status)::text = ANY ((ARRAY['open'::character varying, 'sent_back'::character varying, 'finalized'::character varying])::text[])),
  CONSTRAINT "order_case_events_version_check" CHECK (version > 0)
);
-- Bot reply mode per tenant (MVP 5 FR-5.1), changed by the tenant owner only. No row means the owner has not yet
-- chosen a mode: it reads as 'off'. With 'off' new conversation turns wait for staff and the bot never runs; with
-- 'suggest' or 'auto_send' new turns start under bot handling.
CREATE TABLE "tenant_reply_settings" (
  "tenant_id" character varying(36) NOT NULL,
  -- The reply mode itself is the default inbox's routing rule (agent conversation P4); the mirror column was dropped
  -- in P9c. This row keeps the settings version, its row lock (serializes routing rule changes) and the opt-in below.
  -- Owner opt-in (2026-11-30, replaces D2 for opted-in tenants): in auto_send mode the bot may also send a fully
  -- grounded AI answer itself. It can be enabled only in auto_send mode and once staff-reviewed AI answers meet the
  -- readiness bar; leaving auto_send turns it off.
  "auto_send_answers" boolean NOT NULL DEFAULT false,
  -- Owner opt-in (2026-12-04, replaces D2 for opted-in tenants): in auto_send mode the bot may also send its own
  -- written answer (grounded, cited, routed by Jev, confident) itself. Same readiness bar and rules as above.
  "auto_send_written_answers" boolean NOT NULL DEFAULT false,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id"),
  CONSTRAINT "tenant_reply_settings_version_check" CHECK (version > 0)
);
-- Bot reply proposals (MVP 5 FR-5.2/FR-5.3). A row starts as a durable routing job for one customer message and
-- becomes a proposal tied to its turn, control generation and source (immutable script version or AI run). A
-- proposal whose control generation no longer matches its turn is stale and can never be sent.
CREATE TABLE "messaging_reply_proposals" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "thread_id" uuid NOT NULL,
  "turn_id" uuid NOT NULL,
  "trigger_message_id" uuid NOT NULL,
  "control_generation" bigint NOT NULL,
  "context_revision" bigint NOT NULL,
  "status" character varying(16) NOT NULL,
  "route" character varying(16) NULL,
  "source" character varying(16) NULL,
  "script_version_id" character varying(36) NULL,
  "ai_run_id" character varying(100) NULL,
  "text" text NULL,
  "reason" character varying(64) NULL,
  -- Set when a person asked for this proposal (regenerate); such a proposal is never sent automatically.
  "requested_by" character varying(255) NULL,
  "decided_by" character varying(255) NULL,
  "sent_message_id" uuid NULL,
  -- Whether staff edited the text before sending (status sent only; NULL before this was recorded). Staff-reviewed AI
  -- answers sent unedited count as accepted for the auto-send readiness bar.
  "edited" boolean NULL,
  -- Knowledge sources an AI answer cites (product:<id>, document:<id>, script:<id>, fact:<id>), for staff review.
  "cited_source_ids" jsonb NOT NULL DEFAULT '[]',
  -- The draft message holding this proposal's candidate for review (P6); set while and after it is pending.
  "draft_message_id" uuid NULL,
  "version" bigint NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  -- The bot agent that made this decision (channel routing plan A4); NULL for records older than it.
  "bot_agent_id" uuid NULL,
  -- Token use of the AI run behind the proposal (tenant statistics, EPIC-012). 0 for scripts, handoffs without a run
  -- and rows older than the column; cached tokens are the part of the input the provider served from its prompt cache.
  "ai_input_tokens" bigint NOT NULL DEFAULT 0,
  "ai_output_tokens" bigint NOT NULL DEFAULT 0,
  "ai_cached_input_tokens" bigint NOT NULL DEFAULT 0,
  PRIMARY KEY ("id"),
  CONSTRAINT "messaging_reply_proposals_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "messaging_reply_proposals_turn_fkey" FOREIGN KEY ("tenant_id", "thread_id", "turn_id") REFERENCES "messaging_turns" ("tenant_id", "thread_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_trigger_fkey" FOREIGN KEY ("tenant_id", "trigger_message_id") REFERENCES "messaging_messages" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_draft_fkey" FOREIGN KEY ("tenant_id", "draft_message_id") REFERENCES "messaging_messages" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_sent_fkey" FOREIGN KEY ("tenant_id", "sent_message_id") REFERENCES "messaging_messages" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "messaging_reply_proposals_status_check" CHECK ((status)::text = ANY ((ARRAY['routing'::character varying, 'pending'::character varying, 'sent'::character varying, 'auto_sent'::character varying, 'discarded'::character varying, 'superseded'::character varying, 'handed_off'::character varying, 'no_candidate'::character varying])::text[])),
  CONSTRAINT "messaging_reply_proposals_route_check" CHECK ((route)::text = ANY ((ARRAY['script'::character varying, 'answer'::character varying, 'clarify'::character varying, 'handoff'::character varying])::text[])),
  CONSTRAINT "messaging_reply_proposals_source_check" CHECK ((source)::text = ANY ((ARRAY['script'::character varying, 'ai'::character varying])::text[])),
  CONSTRAINT "messaging_reply_proposals_script_source_check" CHECK (((source)::text = 'script'::text) = (script_version_id IS NOT NULL)),
  CONSTRAINT "messaging_reply_proposals_candidate_check" CHECK (((status)::text = ANY ((ARRAY['pending'::character varying, 'sent'::character varying, 'auto_sent'::character varying, 'discarded'::character varying])::text[])) <= ((source IS NOT NULL) AND (text IS NOT NULL))),
  CONSTRAINT "messaging_reply_proposals_sent_check" CHECK (((status)::text = ANY ((ARRAY['sent'::character varying, 'auto_sent'::character varying])::text[])) = (sent_message_id IS NOT NULL)),
  CONSTRAINT "messaging_reply_proposals_text_check" CHECK ((char_length(text) >= 1) AND (char_length(text) <= 2000)),
  CONSTRAINT "messaging_reply_proposals_generation_check" CHECK (control_generation > 0),
  CONSTRAINT "messaging_reply_proposals_revision_check" CHECK (context_revision > 0),
  CONSTRAINT "messaging_reply_proposals_version_check" CHECK (version > 0),
  CONSTRAINT "messaging_reply_proposals_citations_check" CHECK ((jsonb_typeof(cited_source_ids) = 'array'::text) AND (jsonb_array_length(cited_source_ids) <= 20)),
  CONSTRAINT "messaging_reply_proposals_tokens_check" CHECK ((ai_input_tokens >= 0) AND (ai_output_tokens >= 0) AND (ai_cached_input_tokens >= 0) AND (ai_cached_input_tokens <= ai_input_tokens))
);
-- Decided AI answers of a tenant, newest first: auto-send readiness and the daily auto-send cap.
CREATE INDEX "idx_messaging_reply_proposals_ai_answers" ON "messaging_reply_proposals" ("tenant_id", "updated_at") WHERE (((source)::text = 'ai'::text) AND ((route)::text = 'answer'::text) AND ((status)::text = ANY ((ARRAY['sent'::character varying, 'auto_sent'::character varying, 'discarded'::character varying])::text[])));
-- Proposals of one turn, newest first.
CREATE INDEX "idx_messaging_reply_proposals_turn" ON "messaging_reply_proposals" ("tenant_id", "turn_id", "id" DESC);
-- At most one live (routing or pending) proposal per turn; a newer customer message supersedes the older one.
-- One proposal per draft message, and the draft's proposal by draft ID.
CREATE UNIQUE INDEX "idx_messaging_reply_proposals_draft" ON "messaging_reply_proposals" ("tenant_id", "draft_message_id") WHERE "draft_message_id" IS NOT NULL;
CREATE UNIQUE INDEX "idx_messaging_reply_proposals_one_live" ON "messaging_reply_proposals" ("tenant_id", "turn_id") WHERE ((status)::text = ANY ((ARRAY['routing'::character varying, 'pending'::character varying])::text[]));
-- Owner-managed business knowledge documents (FAQ, policies) the bot may answer from. Every member reads them; only
-- the tenant owner changes them. A deleted document stays as a tombstone (deleted_at) with a newer version, so the
-- AI knowledge removal carries a revision newer than every earlier upsert.
CREATE TABLE "knowledge_documents" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "title" character varying(200) NOT NULL,
  "body" text NOT NULL,
  "tags" jsonb NOT NULL DEFAULT '[]',
  "version" bigint NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "knowledge_documents_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "knowledge_documents_title_check" CHECK ((char_length((title)::text) >= 1) AND (char_length((title)::text) <= 200)),
  CONSTRAINT "knowledge_documents_body_check" CHECK ((char_length(body) >= 1) AND (char_length(body) <= 20000)),
  CONSTRAINT "knowledge_documents_version_check" CHECK (version > 0),
  -- Tags scope the document per bot (tenant bot customization P5): a JSON array of at most 10 strings.
  CONSTRAINT "knowledge_documents_tags_check" CHECK ((jsonb_typeof(tags) = 'array') AND (jsonb_array_length(tags) <= 10))
);
-- Live documents of a tenant, newest change first.
CREATE INDEX "idx_knowledge_documents_tenant_updated" ON "knowledge_documents" ("tenant_id", "updated_at" DESC, "id") WHERE (deleted_at IS NULL);
-- Durable AI knowledge sync queue (transactional outbox): one row per knowledge source, written in the same
-- transaction as the product, script or document change. The sync job reads the source's current state after
-- commit and pushes it to the AI service; fence advances on every enqueue and lease so a stale attempt cannot
-- finish a newer change. revision is the last revision the AI service accepted.
CREATE TABLE "knowledge_sync_jobs" (
  "tenant_id" character varying(36) NOT NULL,
  "source_type" character varying(16) NOT NULL,
  "source_id" character varying(36) NOT NULL,
  "state" character varying(16) NOT NULL,
  "attempts" integer NOT NULL DEFAULT 0,
  "fence" bigint NOT NULL,
  "available_at" timestamptz NOT NULL,
  "last_error" character varying(64) NULL,
  "revision" bigint NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "source_type", "source_id"),
  CONSTRAINT "knowledge_sync_jobs_source_type_check" CHECK ((source_type)::text = ANY ((ARRAY['product'::character varying, 'document'::character varying, 'script'::character varying, 'review'::character varying])::text[])),
  CONSTRAINT "knowledge_sync_jobs_state_check" CHECK ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying, 'done'::character varying, 'failed'::character varying])::text[])),
  CONSTRAINT "knowledge_sync_jobs_attempts_check" CHECK (attempts >= 0),
  CONSTRAINT "knowledge_sync_jobs_fence_check" CHECK (fence > 0)
);
-- Sync work queue: due jobs, oldest first.
CREATE INDEX "idx_knowledge_sync_jobs_due" ON "knowledge_sync_jobs" ("available_at") WHERE ((state)::text = ANY ((ARRAY['pending'::character varying, 'leased'::character varying])::text[]));
-- Staff review of AI answers as examples for the answer model (owner decision 2026-12-04): every AI answer or
-- clarifying question staff send unedited (sent), edit then send (edited) or discard (discarded) is recorded here in
-- the same transaction, then synced to the AI knowledge as source type review. Texts are masked by Go before they
-- are stored (customer name, the conversation's order numbers, phones, emails); the AI ingest masks again. priority
-- (0 low, 1 normal, 2 high) is set by staff and ranks examples for the model. Deleted rows keep a tombstone
-- (deleted_at) so the sync removes them from the AI knowledge; revision advances on every change.
CREATE TABLE "reply_review_examples" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "proposal_id" character varying(36) NOT NULL,
  "outcome" character varying(16) NOT NULL,
  "question" text NOT NULL,
  "ai_text" text NOT NULL,
  "final_text" text NOT NULL,
  "priority" smallint NOT NULL DEFAULT 1,
  "reviewed_by" character varying(255) NOT NULL,
  "revision" bigint NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "deleted_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "reply_review_examples_outcome_check" CHECK ((outcome)::text = ANY ((ARRAY['sent'::character varying, 'edited'::character varying, 'discarded'::character varying])::text[])),
  CONSTRAINT "reply_review_examples_priority_check" CHECK ((priority >= 0) AND (priority <= 2)),
  CONSTRAINT "reply_review_examples_question_check" CHECK ((char_length(question) >= 1) AND (char_length(question) <= 2000)),
  CONSTRAINT "reply_review_examples_ai_text_check" CHECK (char_length(ai_text) <= 4000),
  CONSTRAINT "reply_review_examples_final_text_check" CHECK (char_length(final_text) <= 4000),
  CONSTRAINT "reply_review_examples_revision_check" CHECK (revision > 0)
);
-- One example per reviewed proposal.
CREATE UNIQUE INDEX "uq_reply_review_examples_proposal" ON "reply_review_examples" ("tenant_id", "proposal_id");
-- The staff list: live examples of a tenant, newest first.
CREATE INDEX "idx_reply_review_examples_list" ON "reply_review_examples" ("tenant_id", "id") WHERE (deleted_at IS NULL);
-- Owner-managed canned staff replies ("quick replies"). Every active member reads them; only the tenant owner
-- changes them with an optimistic version. title_key is the Go-lowercased title so case-insensitive uniqueness and
-- ordering do not depend on the database collation. Rows are hard-deleted (no sync or tombstone).
CREATE TABLE "quick_replies" (
  "id" character varying(36) NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "title" character varying(80) NOT NULL,
  "title_key" character varying(160) NOT NULL,
  "body" text NOT NULL,
  "version" bigint NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "quick_replies_title_check" CHECK ((char_length((title)::text) >= 1) AND (char_length((title)::text) <= 80)),
  CONSTRAINT "quick_replies_title_key_check" CHECK (char_length((title_key)::text) >= 1),
  CONSTRAINT "quick_replies_body_check" CHECK ((char_length(body) >= 1) AND (char_length(body) <= 2000)),
  CONSTRAINT "quick_replies_version_check" CHECK (version > 0)
);
-- One title per tenant, case-insensitively; also serves the list order (title_key, id).
CREATE UNIQUE INDEX "uq_quick_replies_tenant_title_key" ON "quick_replies" ("tenant_id", "title_key");
-- Owner-written instructions for the AI that drafts replies (tone, how to address customers, greetings/closings,
-- emphasis). Every active member reads them; only the tenant owner changes them with an optimistic version. A
-- missing row means empty instructions at version 0. They shape wording only: prices, policies and facts stay with
-- Go and the tenant knowledge. The reply router sends them to the AI service as run constraints.
CREATE TABLE "tenant_ai_instructions" (
  "tenant_id" character varying(36) NOT NULL,
  "instructions" text NOT NULL,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id"),
  CONSTRAINT "tenant_ai_instructions_instructions_check" CHECK (char_length(instructions) <= 2000),
  CONSTRAINT "tenant_ai_instructions_version_check" CHECK (version > 0)
);
-- Agent model foundation (agent-based conversation migration P2, 2026-12-03; design
-- agentic-memory/designs/2026-12-03_agent-based-conversation_design.md). Additive: no behavior reads these tables
-- yet. Every tenant has exactly one default bot, bot agent, team ("Sales") and inbox; each current tenant member is
-- an active human agent in the default team, and every non-disconnected channel connection belongs to the default
-- inbox. The API write paths keep this in sync in the same transaction as the change they mirror.
--
-- A bot is the configuration behind a bot agent: brain script|ai and free-form settings. One bot per tenant is the
-- assumed default (owner question Q4); is_default marks the bot the tenant reply mode controls.
CREATE TABLE "bots" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "brain" character varying(16) NOT NULL,
  "is_default" boolean NOT NULL DEFAULT false,
  "settings" jsonb NOT NULL DEFAULT '{}',
  -- Display name (P7b: many bots per tenant; existing bots are named "Bot").
  "name" character varying(80) NOT NULL DEFAULT 'Bot',
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  -- The team of a team bot (brain team): its active members take the inbox's new conversations.
  "team_id" uuid NULL,
  -- The conversation context's agent of this bot (its id), kept here so the bot runtime can find a bot from the agent a
  -- decision or event names without reading conversation tables (DDD plan phase 4). Set when the agent is created.
  "agent_id" uuid NULL,
  -- AI answer opt-ins of an AI bot (channel routing plan B1): send templated price answers / model-written answers
  -- itself once its own staff-reviewed answers meet the readiness bar. Only an AI bot can opt in.
  "auto_send_answers" boolean NOT NULL DEFAULT false,
  "auto_send_written_answers" boolean NOT NULL DEFAULT false,
  PRIMARY KEY ("id"),
  CONSTRAINT "bots_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "bots_tenant_agent_key" UNIQUE ("tenant_id", "agent_id"),
  CONSTRAINT "bots_brain_check" CHECK ((brain)::text = ANY ((ARRAY['script'::character varying, 'ai'::character varying, 'team'::character varying])::text[])),
  CONSTRAINT "bots_team_check" CHECK ((((brain)::text = 'team'::text) = (team_id IS NOT NULL))),
  CONSTRAINT "bots_auto_answers_check" CHECK ((((brain)::text = 'ai'::text) OR (NOT (auto_send_answers OR auto_send_written_answers)))),
  CONSTRAINT "bots_settings_check" CHECK (jsonb_typeof(settings) = 'object'::text),
  CONSTRAINT "bots_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80))
);
CREATE UNIQUE INDEX "uq_bots_tenant_default" ON "bots" ("tenant_id") WHERE is_default;
-- Bot playbook (tenant bot customization P1, design 2026-12-06): how one bot answers customers (persona and style).
-- The row holds the published version pointer and an optimistic version that every playbook change advances; it is
-- created with the first draft. A bot without a published version answers with the tenant's AI instructions.
CREATE TABLE "bot_playbooks" (
  "tenant_id" character varying(36) NOT NULL,
  "bot_id" uuid NOT NULL,
  "active_version_id" uuid NULL,
  "version" bigint NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  -- The content hash that last passed every test case of the bot (P3, owner decision B7) and when. Recording it does
  -- not change the playbook version. Enabling automatic AI answers needs the published content to be this hash.
  "tests_content_hash" character varying(64) NULL,
  "tests_passed_at" timestamptz NULL,
  PRIMARY KEY ("tenant_id", "bot_id"),
  CONSTRAINT "bot_playbooks_tests_check" CHECK ((tests_content_hash IS NULL) = (tests_passed_at IS NULL)),
  CONSTRAINT "bot_playbooks_bot_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "bots" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "bot_playbooks_version_check" CHECK (version > 0)
);
-- Playbook versions: at most one draft (published_at NULL) per bot, edited in place; a published version is never
-- changed again (the service writes only drafts). content is the validated playbook JSON (schema_version inside).
CREATE TABLE "bot_playbook_versions" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "bot_id" uuid NOT NULL,
  "number" bigint NOT NULL,
  "content" jsonb NOT NULL,
  "content_hash" character varying(64) NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "updated_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "published_at" timestamptz NULL,
  "published_by" character varying(255) NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "bot_playbook_versions_tenant_bot_id_key" UNIQUE ("tenant_id", "bot_id", "id"),
  CONSTRAINT "bot_playbook_versions_number_key" UNIQUE ("tenant_id", "bot_id", "number"),
  CONSTRAINT "bot_playbook_versions_playbook_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "bot_playbooks" ("tenant_id", "bot_id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "bot_playbook_versions_number_check" CHECK (number > 0),
  CONSTRAINT "bot_playbook_versions_content_check" CHECK ((jsonb_typeof(content) = 'object'::text) AND (pg_column_size(content) <= 262144)),
  CONSTRAINT "bot_playbook_versions_published_check" CHECK ((published_at IS NULL) = (published_by IS NULL))
);
CREATE UNIQUE INDEX "idx_bot_playbook_versions_one_draft" ON "bot_playbook_versions" ("tenant_id", "bot_id") WHERE (published_at IS NULL);
-- Members the tenant owner allowed to edit bot playbooks, use the playground and manage test cases (tenant bot
-- customization P4, owner decision B4). The owner is implicit and has no row; removing a membership removes the grant.
-- Only the owner changes grants, and a grant never lets a member change bot, inbox or reply-mode settings.
CREATE TABLE "bot_configure_grants" (
  "tenant_id" character varying(36) NOT NULL,
  "user_id" character varying(255) NOT NULL,
  "granted_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "user_id")
);
-- Shop-written test cases of a bot's playbook (P3): a sample conversation and what the bot should do. content is the
-- validated case JSON; at most 10 per bot (service rule).
CREATE TABLE "bot_test_cases" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "bot_id" uuid NOT NULL,
  "name" character varying(80) NOT NULL,
  "content" jsonb NOT NULL,
  "version" bigint NOT NULL,
  "created_by" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "bot_test_cases_bot_fkey" FOREIGN KEY ("tenant_id", "bot_id") REFERENCES "bots" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "bot_test_cases_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80)),
  CONSTRAINT "bot_test_cases_content_check" CHECK ((jsonb_typeof(content) = 'object'::text) AND (pg_column_size(content) <= 32768)),
  CONSTRAINT "bot_test_cases_version_check" CHECK (version > 0)
);
CREATE INDEX "idx_bot_test_cases_bot" ON "bot_test_cases" ("tenant_id", "bot_id", "created_at", "id");
-- The published pointer names a version of the same bot.
ALTER TABLE "bot_playbooks" ADD CONSTRAINT "bot_playbooks_active_version_fkey" FOREIGN KEY ("tenant_id", "bot_id", "active_version_id") REFERENCES "bot_playbook_versions" ("tenant_id", "bot_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
-- An agent is a tenant-scoped actor that can be assigned conversations. A human agent mirrors a tenant member:
-- member_id is the member's user ID (tenant_members.user_id). It has no foreign key on purpose: a removed member's
-- agent stays (disabled) so later assignment history keeps its author. A bot agent points at its bot.
-- review_policy required means the agent's replies wait for staff review (the current suggest mode).
CREATE TABLE "agents" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "type" character varying(16) NOT NULL,
  "member_id" character varying(255) NULL,
  "bot_id" uuid NULL,
  "status" character varying(16) NOT NULL,
  "review_policy" character varying(16) NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  -- kind is how the bot produces replies (types.BotKinds): person (a member), ai, script.
  "kind" character varying(32) NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "agents_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "agents_tenant_member_key" UNIQUE ("tenant_id", "member_id"),
  CONSTRAINT "agents_tenant_bot_key" UNIQUE ("tenant_id", "bot_id"),
  CONSTRAINT "agents_type_check" CHECK ((type)::text = ANY ((ARRAY['human'::character varying, 'bot'::character varying])::text[])),
  CONSTRAINT "agents_link_check" CHECK ((((type)::text = 'human'::text) = (member_id IS NOT NULL)) AND (((type)::text = 'bot'::text) = (bot_id IS NOT NULL))),
  CONSTRAINT "agents_member_id_check" CHECK (char_length((member_id)::text) >= 1),
  CONSTRAINT "agents_status_check" CHECK ((status)::text = ANY ((ARRAY['active'::character varying, 'disabled'::character varying])::text[])),
  CONSTRAINT "agents_review_policy_check" CHECK ((review_policy)::text = ANY ((ARRAY['none'::character varying, 'required'::character varying])::text[])),
  CONSTRAINT "agents_kind_check" CHECK ((kind)::text = ANY ((ARRAY['person'::character varying, 'ai'::character varying, 'script'::character varying, 'team'::character varying])::text[])),
  CONSTRAINT "agents_kind_type_check" CHECK ((((type)::text = 'human'::text) = ((kind)::text = 'person'::text)))
);
-- A team is a named group of agents with a shared queue. is_default marks the tenant's "Sales" team that every
-- member joins.
CREATE TABLE "teams" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" character varying(80) NOT NULL,
  "is_default" boolean NOT NULL DEFAULT false,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "teams_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "teams_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80))
);
CREATE UNIQUE INDEX "uq_teams_tenant_default" ON "teams" ("tenant_id") WHERE is_default;
CREATE TABLE "team_agents" (
  "tenant_id" character varying(36) NOT NULL,
  "team_id" uuid NOT NULL,
  "agent_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "team_id", "agent_id"),
  CONSTRAINT "team_agents_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "team_agents_agent_fkey" FOREIGN KEY ("tenant_id", "agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
CREATE INDEX "idx_team_agents_agent" ON "team_agents" ("tenant_id", "agent_id");
-- An inbox groups channel connections under one routing rule: a new conversation goes to first_agent_id (the bot
-- agent while the tenant reply mode is not off), otherwise straight to fallback_team_id's queue (assumed answer to
-- owner question Q5). is_default marks the inbox that receives every new connection of the tenant.
CREATE TABLE "inboxes" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "name" character varying(80) NOT NULL,
  "is_default" boolean NOT NULL DEFAULT false,
  "first_agent_id" uuid NULL,
  "fallback_team_id" uuid NOT NULL,
  -- Minutes without activity after which an open turn of this inbox closes (P7b, owner decision Q7; default 24 h).
  "turn_inactivity_minutes" integer NOT NULL DEFAULT 1440,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "inboxes_inactivity_check" CHECK (("turn_inactivity_minutes" >= 60) AND ("turn_inactivity_minutes" <= 10080)),
  CONSTRAINT "inboxes_tenant_id_id_key" UNIQUE ("tenant_id", "id"),
  CONSTRAINT "inboxes_first_agent_fkey" FOREIGN KEY ("tenant_id", "first_agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "inboxes_fallback_team_fkey" FOREIGN KEY ("tenant_id", "fallback_team_id") REFERENCES "teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "inboxes_name_check" CHECK ((char_length((name)::text) >= 1) AND (char_length((name)::text) <= 80))
);
CREATE UNIQUE INDEX "uq_inboxes_tenant_default" ON "inboxes" ("tenant_id") WHERE is_default;
-- A channel connection belongs to at most one inbox (primary key on connection_id). Disconnecting removes it.
CREATE TABLE "inbox_connections" (
  "tenant_id" character varying(36) NOT NULL,
  "inbox_id" uuid NOT NULL,
  "connection_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("connection_id"),
  CONSTRAINT "inbox_connections_inbox_fkey" FOREIGN KEY ("tenant_id", "inbox_id") REFERENCES "inboxes" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "inbox_connections_connection_fkey" FOREIGN KEY ("tenant_id", "connection_id") REFERENCES "messaging_connections" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
CREATE INDEX "idx_inbox_connections_inbox" ON "inbox_connections" ("tenant_id", "inbox_id");
-- Turn assignment (P3): tenant-scoped references from messaging_turns into the agent model.
ALTER TABLE "messaging_turns" ADD CONSTRAINT "messaging_turns_assignee_agent_fkey" FOREIGN KEY ("tenant_id", "assignee_agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
ALTER TABLE "messaging_turns" ADD CONSTRAINT "messaging_turns_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
ALTER TABLE "messaging_turns" ADD CONSTRAINT "messaging_turns_inbox_fkey" FOREIGN KEY ("tenant_id", "inbox_id") REFERENCES "inboxes" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
-- Open turns by assigned agent (an agent's work list) and by team queue (unassigned open turns of a team).
CREATE INDEX "idx_messaging_turns_open_agent" ON "messaging_turns" ("tenant_id", "assignee_agent_id") WHERE "lifecycle" = 'open' AND "assignee_agent_id" IS NOT NULL;
CREATE INDEX "idx_messaging_turns_open_team_queue" ON "messaging_turns" ("tenant_id", "team_id") WHERE "lifecycle" = 'open' AND "assignee_agent_id" IS NULL;
-- Message author (P6): tenant-scoped reference into the agent model.
ALTER TABLE "messaging_messages" ADD CONSTRAINT "messaging_messages_author_agent_fkey" FOREIGN KEY ("tenant_id", "author_agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
ALTER TABLE "messaging_reply_proposals" ADD CONSTRAINT "messaging_reply_proposals_bot_agent_fkey" FOREIGN KEY ("tenant_id", "bot_agent_id") REFERENCES "agents" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE NO ACTION;
-- Bot runtime decisions (agent conversation P8/P9). The bot worker records one row per customer message event it
-- handled (event_id deduplicates redeliveries) and one per staff ask-bot request (event_id = the request's own ID,
-- requested_by = the member): its pending AI run (id = run ID = the bot send request ID) until the candidate is sent
-- through the bot action endpoint. Shadow rows are history from the P8c comparison.
CREATE TABLE "bot_runtime_decisions" (
  "id" uuid NOT NULL,
  "tenant_id" character varying(36) NOT NULL,
  "event_id" uuid NOT NULL,
  "turn_id" uuid NOT NULL,
  "thread_id" uuid NOT NULL,
  "trigger_message_id" uuid NOT NULL,
  "bot_agent_id" uuid NOT NULL,
  -- The member who asked for this decision (ask-bot); NULL for a customer message.
  "requested_by" character varying(255) NULL,
  "mode" character varying(8) NOT NULL,
  "status" character varying(16) NOT NULL,
  "route" character varying(16) NULL,
  "script_version_id" character varying(36) NULL,
  "outcome" character varying(32) NULL,
  "reason" character varying(64) NULL,
  "turn_version" bigint NOT NULL,
  "control_generation" bigint NOT NULL,
  "context_revision" bigint NOT NULL,
  "attempts" integer NOT NULL DEFAULT 0,
  "available_at" timestamptz NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "bot_runtime_decisions_event_key" UNIQUE ("event_id"),
  CONSTRAINT "bot_runtime_decisions_mode_check" CHECK ("mode" IN ('shadow', 'act')),
  CONSTRAINT "bot_runtime_decisions_status_check" CHECK ("status" IN ('waiting', 'done')),
  CONSTRAINT "bot_runtime_decisions_route_check" CHECK ("route" IS NULL OR "route" IN ('script', 'answer', 'clarify', 'handoff', 'ai'))
);
-- Act-mode work queue: waiting AI runs that are due, oldest first.
CREATE INDEX "idx_bot_runtime_decisions_waiting" ON "bot_runtime_decisions" ("available_at") WHERE "status" = 'waiting';
-- Decisions of a turn (the desk shows a waiting one as the bot preparing a reply).
CREATE INDEX "idx_bot_runtime_decisions_turn" ON "bot_runtime_decisions" ("tenant_id", "turn_id") WHERE "status" = 'waiting';

-- Tenant statistics rollup (EPIC-012). Derived data: the stats worker recomputes whole hours from the conversation tables
-- above and may rewrite these tables at any time; they are never a source of truth and nothing else writes them. A
-- dimension without a value (a simulator thread has no connection, an inbound message has no bot) uses the nil UUID so it
-- can sit in the primary key. bucket_hour is a UTC hour boundary.
CREATE TABLE "stats_hourly" (
  "tenant_id" character varying(36) NOT NULL,
  "bucket_hour" timestamptz NOT NULL,
  "connection_id" uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  "bot_agent_id" uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  -- Messages by creation hour; drafts are not messages. failed_messages are outbound with delivery_status failed.
  "inbound_messages" bigint NOT NULL DEFAULT 0,
  "outbound_messages" bigint NOT NULL DEFAULT 0,
  "failed_messages" bigint NOT NULL DEFAULT 0,
  -- Threads created in the hour (new customers) and turns (sessions) closed in the hour.
  "new_conversations" bigint NOT NULL DEFAULT 0,
  "closed_conversations" bigint NOT NULL DEFAULT 0,
  -- Reply proposals by creation hour: handed to staff, and AI answers sent (auto_sent included), sent without staff,
  -- discarded by staff, failed to run, or held for staff review by a guardrail (internal id in text, playbook rule).
  -- ai_held is an approximation: the AI service does not persist guardrail verdicts.
  "handoffs" bigint NOT NULL DEFAULT 0,
  "ai_sent" bigint NOT NULL DEFAULT 0,
  "ai_auto_sent" bigint NOT NULL DEFAULT 0,
  "ai_discarded" bigint NOT NULL DEFAULT 0,
  "ai_errors" bigint NOT NULL DEFAULT 0,
  "ai_held" bigint NOT NULL DEFAULT 0,
  -- First reply time: for each turn whose first staff or bot reply fell in the hour, the milliseconds from its first
  -- customer message; stored as sum and count so any range averages exactly.
  "first_response_ms_sum" bigint NOT NULL DEFAULT 0,
  "first_response_count" bigint NOT NULL DEFAULT 0,
  "ai_input_tokens" bigint NOT NULL DEFAULT 0,
  "ai_output_tokens" bigint NOT NULL DEFAULT 0,
  "ai_cached_input_tokens" bigint NOT NULL DEFAULT 0,
  PRIMARY KEY ("tenant_id", "bucket_hour", "connection_id", "bot_agent_id"),
  CONSTRAINT "stats_hourly_counts_check" CHECK ((inbound_messages >= 0) AND (outbound_messages >= 0) AND (failed_messages >= 0) AND (new_conversations >= 0) AND (closed_conversations >= 0) AND (handoffs >= 0) AND (ai_sent >= 0) AND (ai_auto_sent >= 0) AND (ai_discarded >= 0) AND (ai_errors >= 0) AND (ai_held >= 0) AND (first_response_ms_sum >= 0) AND (first_response_count >= 0) AND (ai_input_tokens >= 0) AND (ai_output_tokens >= 0) AND (ai_cached_input_tokens >= 0))
);

-- Customers (threads) that wrote at least one message in the hour, so any range counts distinct customers exactly.
CREATE TABLE "stats_active_customers" (
  "tenant_id" character varying(36) NOT NULL,
  "bucket_hour" timestamptz NOT NULL,
  "thread_id" uuid NOT NULL,
  "connection_id" uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
  PRIMARY KEY ("tenant_id", "bucket_hour", "thread_id")
);

-- How far the stats worker has rolled up: hours before rolled_through are final apart from a lookback the next run
-- recomputes.
CREATE TABLE "stats_rollup_state" (
  "name" character varying(32) NOT NULL,
  "rolled_through" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("name")
);

-- The rollup scans a recent window of each source by time. BRIN keeps the write cost of these append-ordered columns
-- negligible; turns are scanned by closing time on a small partial index.
CREATE INDEX "idx_messaging_messages_created_brin" ON "messaging_messages" USING brin ("created_at");
CREATE INDEX "idx_messaging_threads_created_brin" ON "messaging_threads" USING brin ("created_at");
CREATE INDEX "idx_messaging_reply_proposals_created_brin" ON "messaging_reply_proposals" USING brin ("created_at");
CREATE INDEX "idx_messaging_turns_closed_at" ON "messaging_turns" ("closed_at") WHERE "closed_at" IS NOT NULL;

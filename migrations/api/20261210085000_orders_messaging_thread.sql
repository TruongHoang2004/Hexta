-- Modify "orders" table
ALTER TABLE "orders" ADD COLUMN "messaging_thread_id" uuid NULL;
-- Create index "idx_orders_messaging_thread" to table: "orders"
CREATE INDEX "idx_orders_messaging_thread" ON "orders" ("tenant_id", "messaging_thread_id") WHERE (messaging_thread_id IS NOT NULL);
-- Orders created from a conversation session before this column existed learn their thread from that session. New
-- orders carry it from creation, so this is the only time the order table reads conversation data.
UPDATE "orders" SET "messaging_thread_id" = "messaging_turns"."thread_id"
  FROM "messaging_turns"
  WHERE "messaging_turns"."tenant_id" = "orders"."tenant_id" AND "messaging_turns"."id" = "orders"."messaging_turn_id"
    AND "orders"."messaging_turn_id" IS NOT NULL AND "orders"."messaging_thread_id" IS NULL;

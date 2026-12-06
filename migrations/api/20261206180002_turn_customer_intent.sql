-- Modify "messaging_turns" table
ALTER TABLE "messaging_turns" ADD CONSTRAINT "messaging_turns_customer_intent_check" CHECK ((customer_intent)::text = ANY ((ARRAY['purchase'::character varying, 'after_sales'::character varying, 'information'::character varying])::text[])), ADD COLUMN "customer_intent" character varying(16) NULL;

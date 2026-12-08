-- Modify "outbound_events" table
ALTER TABLE "connector"."outbound_events" DROP CONSTRAINT "outbound_events_topic_check", ADD CONSTRAINT "outbound_events_topic_check" CHECK (topic = ANY (ARRAY['hexta.outbound.result.v1'::text, 'hexta.connector.health.v1'::text, 'hexta.publishing.result.v1'::text]));

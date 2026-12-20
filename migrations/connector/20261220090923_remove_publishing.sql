-- Publishing was removed: its pending results have no consumer, and the topic leaves the allowed set below.
DELETE FROM "connector"."outbound_events" WHERE topic = 'hexta.publishing.result.v1';
-- Modify "outbound_events" table
ALTER TABLE "connector"."outbound_events" DROP CONSTRAINT "outbound_events_topic_check", ADD CONSTRAINT "outbound_events_topic_check" CHECK (topic = ANY (ARRAY['hexta.outbound.result.v1'::text, 'hexta.connector.health.v1'::text]));
-- Drop "publish_jobs" table
DROP TABLE "connector"."publish_jobs";

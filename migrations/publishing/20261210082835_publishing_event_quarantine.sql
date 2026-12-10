-- Create "publishing_event_quarantine" table
CREATE TABLE "public"."publishing_event_quarantine" (
  "identity" text NOT NULL,
  "reason" text NOT NULL,
  "received_at" timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY ("identity")
);

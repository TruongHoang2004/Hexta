-- Modify "channels" table
ALTER TABLE "channels" ADD COLUMN "granted_scopes" text NOT NULL DEFAULT '';

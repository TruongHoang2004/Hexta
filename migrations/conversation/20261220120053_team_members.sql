-- Create "team_members" table
CREATE TABLE "public"."team_members" (
  "tenant_id" character varying(36) NOT NULL,
  "team_id" uuid NOT NULL,
  "member_id" character varying(255) NOT NULL,
  "created_at" timestamptz NOT NULL,
  PRIMARY KEY ("tenant_id", "team_id", "member_id"),
  CONSTRAINT "team_members_team_fkey" FOREIGN KEY ("tenant_id", "team_id") REFERENCES "public"."teams" ("tenant_id", "id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_team_members_member" to table: "team_members"
CREATE INDEX "idx_team_members_member" ON "public"."team_members" ("tenant_id", "member_id");

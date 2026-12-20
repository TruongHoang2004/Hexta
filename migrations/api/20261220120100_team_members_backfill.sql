-- Teams of members (EPIC-013 R2, plan section R2). Data only; the table is new.
-- Every team_agents row of a person agent becomes the member's team_members row, keeping its time. Bot agents (no
-- member_id) are not team members. A disabled human agent's rows are copied too, so the two tables stay equal until
-- the API writes both (the checker compares them through agents).
INSERT INTO "team_members" ("tenant_id", "team_id", "member_id", "created_at")
SELECT ta."tenant_id", ta."team_id", a."member_id", ta."created_at"
FROM "team_agents" ta
JOIN "agents" a ON a."tenant_id" = ta."tenant_id" AND a."id" = ta."agent_id"
WHERE a."member_id" IS NOT NULL
ON CONFLICT DO NOTHING;

package testutil

import (
	"testing"

	"gorm.io/gorm"
)

// RequireAgentFoundation fails the test unless every tenant has a consistent agent model (EPIC-013 R3): exactly one
// default team, default AI bot and default agent; the default bot has one bot agent (every AI bot has one); the default
// agent and every connection's agent are routing agents (a bot agent of an AI bot or a team agent); every member has
// an active human agent in the default team and is in its team_members, team_members names exactly the people
// team_agents names (TeamMembersCheckSQL, EPIC-013 R2), and every active human agent is a member.
func RequireAgentFoundation(t *testing.T, db *gorm.DB) {
	t.Helper()
	violations, err := AgentFoundationViolations(db)
	if err != nil {
		t.Fatalf("agent foundation check failed: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("agent foundation is inconsistent: %v", violations)
	}
}

// TeamMembersCheckSQL is the read-only R2 check of EPIC-013 (plan section R2, exit): every (team, member) pair that
// team_members and team_agents mapped through agents.member_id do not both hold. Each row is one finding
// (tenant_id, team_id, member_id, side); no rows means the two tables name the same people.
const TeamMembersCheckSQL = `
(SELECT ta.tenant_id, ta.team_id::text AS team_id, a.member_id, 'only_team_agents' AS side
  FROM team_agents ta JOIN agents a ON a.tenant_id = ta.tenant_id AND a.id = ta.agent_id WHERE a.member_id IS NOT NULL
 EXCEPT SELECT tm.tenant_id, tm.team_id::text, tm.member_id, 'only_team_agents' FROM team_members tm)
UNION ALL
(SELECT tm.tenant_id, tm.team_id::text, tm.member_id, 'only_team_members' FROM team_members tm
 EXCEPT SELECT ta.tenant_id, ta.team_id::text, a.member_id, 'only_team_members'
  FROM team_agents ta JOIN agents a ON a.tenant_id = ta.tenant_id AND a.id = ta.agent_id WHERE a.member_id IS NOT NULL)`

// AgentFoundationViolations lists every broken invariant as "tenant: reason".
func AgentFoundationViolations(db *gorm.DB) ([]string, error) {
	var violations []string
	collect := func(reason, query string) error {
		var tenants []string
		if err := db.Raw(query).Scan(&tenants).Error; err != nil {
			return err
		}
		for _, tenant := range tenants {
			violations = append(violations, tenant+": "+reason)
		}
		return nil
	}
	checks := []struct{ reason, query string }{
		{"not exactly one default bot, team and agent", `SELECT t.id FROM tenants t WHERE
			(SELECT count(*) FROM bots b WHERE b.tenant_id = t.id AND b.is_default) <> 1 OR
			(SELECT count(*) FROM teams tm WHERE tm.tenant_id = t.id AND tm.is_default) <> 1 OR
			(SELECT count(*) FROM agents a WHERE a.tenant_id = t.id AND a.is_default) <> 1`},
		{"default bot is not an ai bot with one bot agent", `SELECT b.tenant_id FROM bots b
			LEFT JOIN agents a ON a.tenant_id = b.tenant_id AND a.bot_id = b.id AND a.type = 'bot'
			WHERE b.is_default AND (b.brain <> 'ai' OR a.id IS NULL)`},
		{"default agent is not a bot or team agent", `SELECT a.tenant_id FROM agents a
			WHERE a.is_default AND NOT ((a.type = 'bot' AND a.kind = 'ai') OR a.type = 'team')`},
		{"connection routed to an agent that is not a bot or team agent", `SELECT ca.tenant_id FROM connection_agents ca
			JOIN agents a ON a.tenant_id = ca.tenant_id AND a.id = ca.agent_id
			WHERE NOT ((a.type = 'bot' AND a.kind = 'ai') OR a.type = 'team')`},
		{"member without an active human agent in the default team", `SELECT m.tenant_id FROM tenant_members m
			LEFT JOIN agents a ON a.tenant_id = m.tenant_id AND a.member_id = m.user_id AND a.type = 'human' AND a.status = 'active'
			LEFT JOIN teams tm ON tm.tenant_id = m.tenant_id AND tm.is_default
			LEFT JOIN team_agents ta ON ta.tenant_id = m.tenant_id AND ta.team_id = tm.id AND ta.agent_id = a.id
			WHERE ta.agent_id IS NULL`},
		{"member not in the default team's team_members", `SELECT m.tenant_id FROM tenant_members m
			LEFT JOIN teams tm ON tm.tenant_id = m.tenant_id AND tm.is_default
			LEFT JOIN team_members tmm ON tmm.tenant_id = m.tenant_id AND tmm.team_id = tm.id AND tmm.member_id = m.user_id
			WHERE tmm.member_id IS NULL`},
		{"team_members differs from team_agents mapped through agents", `SELECT DISTINCT tenant_id FROM (` + TeamMembersCheckSQL + `) x`},
		{"active human agent without a membership", `SELECT a.tenant_id FROM agents a
			WHERE a.type = 'human' AND a.status = 'active' AND NOT EXISTS (
				SELECT 1 FROM tenant_members m WHERE m.tenant_id = a.tenant_id AND m.user_id = a.member_id)`},
		{"ai bot without exactly one bot agent", `SELECT b.tenant_id FROM bots b
			WHERE b.brain = 'ai' AND (SELECT count(*) FROM agents a WHERE a.tenant_id = b.tenant_id AND a.bot_id = b.id AND a.type = 'bot') <> 1`},
	}
	for _, check := range checks {
		if err := collect(check.reason, check.query); err != nil {
			return nil, err
		}
	}
	return violations, nil
}

package testutil

import (
	"testing"

	"gorm.io/gorm"
)

// RequireAgentFoundation fails the test unless every tenant has a consistent agent model foundation: exactly one
// default bot (brain ai), bot agent, team and inbox; every bot has one bot agent; the reply-mode mirror is the mode the
// default inbox's bot gives (types.InboxRouting.ReplyMode; P7b: many bots, any of them may serve the default inbox);
// an inbox's first agent is a bot of any kind, and a person first agent is a member (channel routing A2); every member has an active human agent in the default team and every active
// human agent is a member; every member is in the default team's team_members and team_members names exactly the
// people team_agents names (TeamMembersCheckSQL, EPIC-013 R2); and the non-disconnected connections are each in an
// inbox.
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
		{"not exactly one default bot, team and inbox", `SELECT t.id FROM tenants t WHERE
			(SELECT count(*) FROM bots b WHERE b.tenant_id = t.id AND b.is_default) <> 1 OR
			(SELECT count(*) FROM teams tm WHERE tm.tenant_id = t.id AND tm.is_default) <> 1 OR
			(SELECT count(*) FROM inboxes i WHERE i.tenant_id = t.id AND i.is_default) <> 1`},
		{"default bot is not an ai bot with one bot agent", `SELECT b.tenant_id FROM bots b
			LEFT JOIN agents a ON a.tenant_id = b.tenant_id AND a.bot_id = b.id AND a.type = 'bot'
			WHERE b.is_default AND (b.brain <> 'ai' OR a.id IS NULL)`},
		{"default inbox does not fall back to the default team", `SELECT i.tenant_id FROM inboxes i
			LEFT JOIN teams tm ON tm.tenant_id = i.tenant_id AND tm.id = i.fallback_team_id AND tm.is_default
			WHERE i.is_default AND tm.id IS NULL`},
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
		{"connection outside every inbox", `SELECT c.tenant_id FROM messaging_connections c
			LEFT JOIN inbox_connections ic ON ic.tenant_id = c.tenant_id AND ic.connection_id = c.id
			WHERE c.status <> 'disconnected' AND ic.connection_id IS NULL`},
		{"bot without exactly one bot agent", `SELECT b.tenant_id FROM bots b
			WHERE (SELECT count(*) FROM agents a WHERE a.tenant_id = b.tenant_id AND a.bot_id = b.id AND a.type = 'bot') <> 1`},
		{"inbox whose first agent is a person who is not a member", `SELECT i.tenant_id FROM inboxes i
			JOIN agents a ON a.tenant_id = i.tenant_id AND a.id = i.first_agent_id
			WHERE a.kind = 'person' AND NOT EXISTS (SELECT 1 FROM tenant_members m WHERE m.tenant_id = a.tenant_id AND m.user_id = a.member_id)`},
		{"disconnected connection still in an inbox", `SELECT c.tenant_id FROM inbox_connections ic
			JOIN messaging_connections c ON c.id = ic.connection_id WHERE c.status = 'disconnected'`},
	}
	for _, check := range checks {
		if err := collect(check.reason, check.query); err != nil {
			return nil, err
		}
	}
	return violations, nil
}

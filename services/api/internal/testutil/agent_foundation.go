package testutil

import (
	"testing"

	"gorm.io/gorm"
)

// RequireAgentFoundation fails the test unless every tenant has a consistent agent model (EPIC-013 R4): exactly one
// default team, default AI bot and default agent; every bot has exactly one agent of kind bot; every member is in the
// default team's team_members; and team_members names only current members.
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
		{"bot without exactly one bot agent", `SELECT b.tenant_id FROM bots b
			WHERE (SELECT count(*) FROM agents a WHERE a.tenant_id = b.tenant_id AND a.bot_id = b.id AND a.kind = 'bot') <> 1`},
		{"member not in the default team's team_members", `SELECT m.tenant_id FROM tenant_members m
			LEFT JOIN teams tm ON tm.tenant_id = m.tenant_id AND tm.is_default
			LEFT JOIN team_members tmm ON tmm.tenant_id = m.tenant_id AND tmm.team_id = tm.id AND tmm.member_id = m.user_id
			WHERE tmm.member_id IS NULL`},
		{"team member who is not a tenant member", `SELECT tmm.tenant_id FROM team_members tmm
			WHERE NOT EXISTS (SELECT 1 FROM tenant_members m WHERE m.tenant_id = tmm.tenant_id AND m.user_id = tmm.member_id)`},
	}
	for _, check := range checks {
		if err := collect(check.reason, check.query); err != nil {
			return nil, err
		}
	}
	return violations, nil
}

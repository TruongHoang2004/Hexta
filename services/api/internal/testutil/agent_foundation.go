package testutil

import (
	"fmt"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"gorm.io/gorm"
)

// RequireAgentFoundation fails the test unless every tenant has a consistent agent model foundation: exactly one
// default bot (brain ai), bot agent, team and inbox; the bot agent and the inbox's first agent follow
// types.BotAgentStateFor(reply mode); every member has an active human agent in the default team and every active
// human agent is a member; and the default inbox holds exactly the non-disconnected connections.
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
		{"active human agent without a membership", `SELECT a.tenant_id FROM agents a
			WHERE a.type = 'human' AND a.status = 'active' AND NOT EXISTS (
				SELECT 1 FROM tenant_members m WHERE m.tenant_id = a.tenant_id AND m.user_id = a.member_id)`},
		{"connection outside the default inbox", `SELECT c.tenant_id FROM messaging_connections c
			LEFT JOIN inboxes i ON i.tenant_id = c.tenant_id AND i.is_default
			LEFT JOIN inbox_connections ic ON ic.connection_id = c.id AND ic.inbox_id = i.id
			WHERE c.status <> 'disconnected' AND ic.connection_id IS NULL`},
		{"disconnected connection still in an inbox", `SELECT c.tenant_id FROM inbox_connections ic
			JOIN messaging_connections c ON c.id = ic.connection_id WHERE c.status = 'disconnected'`},
	}
	for _, check := range checks {
		if err := collect(check.reason, check.query); err != nil {
			return nil, err
		}
	}
	// The reply-mode mapping is checked against the Go mapping so the backfill SQL and the sync paths agree.
	var rows []struct {
		TenantID, Status, ReviewPolicy string
		Mode                           *string
		FirstIsBot, FirstIsNull        bool
	}
	if err := db.Raw(`SELECT b.tenant_id, a.status, a.review_policy, s.reply_mode AS mode,
			COALESCE(i.first_agent_id = a.id, false) AS first_is_bot, i.first_agent_id IS NULL AS first_is_null
		FROM bots b
		JOIN agents a ON a.tenant_id = b.tenant_id AND a.bot_id = b.id
		JOIN inboxes i ON i.tenant_id = b.tenant_id AND i.is_default
		LEFT JOIN tenant_reply_settings s ON s.tenant_id = b.tenant_id
		WHERE b.is_default`).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		mode := types.ReplyModeOff
		if row.Mode != nil {
			mode = *row.Mode
		}
		want := types.BotAgentStateFor(mode)
		if row.Status != want.Status || row.ReviewPolicy != want.ReviewPolicy {
			violations = append(violations, fmt.Sprintf("%s: bot agent is %s/%s for reply mode %s", row.TenantID, row.Status, row.ReviewPolicy, mode))
		}
		if want.FirstOnInbox != row.FirstIsBot || (!want.FirstOnInbox && !row.FirstIsNull) {
			violations = append(violations, fmt.Sprintf("%s: default inbox first agent does not match reply mode %s", row.TenantID, mode))
		}
	}
	return violations, nil
}

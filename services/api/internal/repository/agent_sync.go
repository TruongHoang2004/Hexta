package repository

import (
	"context"
	stderrors "errors"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/agentmodel"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// agentSync keeps the agent model consistent with the rows it mirrors: tenant members and channel connections. It
// runs on the caller's transaction handle, so the mirror commits or rolls back with the change it follows. It returns
// raw database errors; each caller maps them with its own safe error mapping.
//
// Invariant per tenant (EPIC-013, E10): one default team ("Sales") holding every current member; one default AI bot
// ("Bot") with its bot agent, disabled; exactly one default agent (a new tenant's is a team agent of the default team,
// so staff answers first and the bot is opt-in); and every agent has a team. A connection without a connection_agents
// row routes to the default agent. ensureDefaults repairs a tenant that predates this or was created outside these
// paths.
type agentSync struct{ db *gorm.DB }

func newAgentSync(ctx context.Context, db *gorm.DB) agentSync {
	return agentSync{db.WithContext(ctx)}
}

type agentDefaults struct {
	BotID, BotAgentID, TeamID, AgentID string
}

func (d agentDefaults) complete() bool {
	return d.BotID != "" && d.BotAgentID != "" && d.TeamID != "" && d.AgentID != ""
}

func (s agentSync) defaults(tenant string) (agentDefaults, error) {
	var row struct{ BotID, BotAgentID, TeamID, AgentID *string }
	err := s.db.Raw(`SELECT b.id AS bot_id, ba.id AS bot_agent_id, tm.id AS team_id, da.id AS agent_id
		FROM tenants t
		LEFT JOIN bots b ON b.tenant_id = t.id AND b.is_default
		LEFT JOIN agents ba ON ba.tenant_id = t.id AND ba.bot_id = b.id
		LEFT JOIN teams tm ON tm.tenant_id = t.id AND tm.is_default
		LEFT JOIN agents da ON da.tenant_id = t.id AND da.is_default
		WHERE t.id = ?`, tenant).Scan(&row).Error
	if err != nil {
		return agentDefaults{}, err
	}
	value := func(v *string) string {
		if v == nil {
			return ""
		}
		return *v
	}
	return agentDefaults{BotID: value(row.BotID), BotAgentID: value(row.BotAgentID), TeamID: value(row.TeamID), AgentID: value(row.AgentID)}, nil
}

// ensureDefaults returns the tenant's default bot, bot agent, team and default agent, creating whichever is missing
// (E10: the default team, a disabled default AI bot with its agent, and a team agent of the default team as the default
// agent). Inserts use ON CONFLICT DO NOTHING on the per-tenant default indexes, so concurrent callers converge.
func (s agentSync) ensureDefaults(tenant string) (agentDefaults, error) {
	d, err := s.defaults(tenant)
	if err != nil || d.complete() {
		return d, err
	}
	now := time.Now().UTC()
	if d.TeamID == "" {
		if err := s.db.Exec(`INSERT INTO teams (id, tenant_id, name, is_default, created_at, updated_at)
			VALUES (?, ?, ?, true, ?, ?) ON CONFLICT (tenant_id) WHERE is_default DO NOTHING`,
			uuid.NewString(), tenant, types.DefaultTeamName, now, now).Error; err != nil {
			return d, err
		}
		if d, err = s.defaults(tenant); err != nil {
			return d, err
		}
	}
	if d.BotID == "" {
		if err := s.db.Exec(`INSERT INTO bots (id, tenant_id, name, is_default, settings, created_at, updated_at)
			VALUES (?, ?, ?, true, '{}'::jsonb, ?, ?) ON CONFLICT (tenant_id) WHERE is_default DO NOTHING`,
			uuid.NewString(), tenant, types.DefaultBotName, now, now).Error; err != nil {
			return d, err
		}
		if d, err = s.defaults(tenant); err != nil {
			return d, err
		}
	}
	if d.BotAgentID == "" {
		// The default bot's agent starts disabled with review required; the owner turns it on (E10).
		if err := s.db.Exec(`INSERT INTO agents (id, tenant_id, kind, bot_id, status, review_policy, name, team_id, created_at, updated_at)
			SELECT ?, ?, ?, b.id, ?, ?, b.name, ?, ?, ? FROM bots b WHERE b.tenant_id = ? AND b.id = ?
			ON CONFLICT ON CONSTRAINT agents_tenant_bot_key DO NOTHING`,
			uuid.NewString(), tenant, types.AgentKindBot, types.AgentStatusDisabled, types.ReviewPolicyRequired, d.TeamID, now, now,
			tenant, d.BotID).Error; err != nil {
			return d, err
		}
		// The bot registry records its agent, then the default bot is announced like any other bot.
		if err := s.db.Exec(`UPDATE bots SET agent_id = (SELECT id FROM agents WHERE tenant_id = ? AND bot_id = ?) WHERE tenant_id = ? AND id = ? AND agent_id IS NULL`,
			tenant, d.BotID, tenant, d.BotID).Error; err != nil {
			return d, err
		}
		if err := emitBotChangedOn(s.db, tenant, d.BotID); err != nil {
			return d, err
		}
	}
	if d.AgentID == "" {
		if err := s.db.Exec(`INSERT INTO agents (id, tenant_id, kind, status, review_policy, name, team_id, is_default, created_at, updated_at)
			SELECT ?, ?, ?, ?, ?, tm.name, tm.id, true, ?, ? FROM teams tm WHERE tm.tenant_id = ? AND tm.is_default
			ON CONFLICT (tenant_id) WHERE is_default DO NOTHING`,
			uuid.NewString(), tenant, types.AgentKindTeam, types.AgentStatusActive, types.ReviewPolicyNone, now, now, tenant).Error; err != nil {
			return d, err
		}
	}
	if d, err = s.defaults(tenant); err != nil {
		return d, err
	}
	if !d.complete() {
		return d, stderrors.New("agent defaults are incomplete")
	}
	return d, nil
}

// memberJoined puts a new member in the tenant's default team, which holds every current member.
func (s agentSync) memberJoined(tenant, user string) error {
	d, err := s.ensureDefaults(tenant)
	if err != nil {
		return err
	}
	return s.db.Exec(`INSERT INTO team_members (tenant_id, team_id, member_id, created_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		tenant, d.TeamID, user, time.Now().UTC()).Error
}

// memberLeft takes a removed member out of every team of the tenant. The caller removes the membership in the same
// transaction. No removal path calls it yet: the API has no member removal today; whichever adds one must call this.
// Until then a removed member's team rows would be inert anyway: team membership is checked against current tenant
// membership at action time.
func (s agentSync) memberLeft(tenant, user string) error {
	return s.db.Where("tenant_id = ? AND member_id = ?", tenant, user).Delete(&agentmodel.TeamMember{}).Error
}

// connectionAdded routes a new channel connection to the tenant's default agent (connection_agents); a connection that
// already has an agent keeps it. A disconnected connection keeps its row (design 5): a reconnect creates a new
// connection, and the old row is inert.
func (s agentSync) connectionAdded(tenant, connection string) error {
	d, err := s.ensureDefaults(tenant)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	return s.db.Exec(`INSERT INTO connection_agents (connection_id, tenant_id, agent_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (connection_id) DO NOTHING`, connection, tenant, d.AgentID, now, now).Error
}

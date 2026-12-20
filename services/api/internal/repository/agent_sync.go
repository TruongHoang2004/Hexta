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

// agentSync keeps the agent model foundation (bots, agents, teams, inboxes) consistent with the rows it mirrors:
// tenant members, channel connections and the reply mode. It runs on the caller's transaction handle, so the
// mirror commits or rolls back with the change it follows. It returns raw database errors; each caller maps them
// with its own safe error mapping.
//
// Invariant per tenant: one default bot (brain ai) with one bot agent whose state follows
// types.BotAgentStateFor(reply mode), one default "Sales" team holding every current member's active human agent,
// and one default inbox (fallback = Sales, first agent = the bot agent while it is first on the inbox) holding every
// non-disconnected connection. The backfill migration established it for existing tenants; ensureDefaults repairs a
// tenant that predates it or was created outside these paths.
type agentSync struct{ db *gorm.DB }

func newAgentSync(ctx context.Context, db *gorm.DB) agentSync {
	return agentSync{db.WithContext(ctx)}
}

type agentDefaults struct {
	BotID, BotAgentID, TeamID, InboxID string
}

func (d agentDefaults) complete() bool {
	return d.BotID != "" && d.BotAgentID != "" && d.TeamID != "" && d.InboxID != ""
}

func (s agentSync) defaults(tenant string) (agentDefaults, error) {
	var row struct{ BotID, BotAgentID, TeamID, InboxID *string }
	err := s.db.Raw(`SELECT b.id AS bot_id, a.id AS bot_agent_id, tm.id AS team_id, i.id AS inbox_id
		FROM tenants t
		LEFT JOIN bots b ON b.tenant_id = t.id AND b.is_default
		LEFT JOIN agents a ON a.tenant_id = t.id AND a.bot_id = b.id
		LEFT JOIN teams tm ON tm.tenant_id = t.id AND tm.is_default
		LEFT JOIN inboxes i ON i.tenant_id = t.id AND i.is_default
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
	return agentDefaults{BotID: value(row.BotID), BotAgentID: value(row.BotAgentID), TeamID: value(row.TeamID), InboxID: value(row.InboxID)}, nil
}

// ensureDefaults returns the tenant's default bot, bot agent, team and inbox, creating whichever is missing. Inserts
// use ON CONFLICT DO NOTHING on the per-tenant default indexes, so concurrent callers converge on the same rows.
func (s agentSync) ensureDefaults(tenant string) (agentDefaults, error) {
	d, err := s.defaults(tenant)
	if err != nil || d.complete() {
		return d, err
	}
	now := time.Now().UTC()
	if d.BotID == "" {
		if err := s.db.Exec(`INSERT INTO bots (id, tenant_id, brain, is_default, settings, created_at, updated_at)
			VALUES (?, ?, ?, true, '{}'::jsonb, ?, ?) ON CONFLICT (tenant_id) WHERE is_default DO NOTHING`,
			uuid.NewString(), tenant, types.BotBrainAI, now, now).Error; err != nil {
			return d, err
		}
		if d, err = s.defaults(tenant); err != nil {
			return d, err
		}
	}
	if d.BotAgentID == "" {
		// A missing bot agent is created disabled (reply mode off); the owner turns it on (P9c: no stored mode).
		state := types.BotAgentStateFor(types.ReplyModeOff)
		if err := s.db.Exec(`INSERT INTO agents (id, tenant_id, type, kind, bot_id, status, review_policy, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT ON CONSTRAINT agents_tenant_bot_key DO NOTHING`,
			uuid.NewString(), tenant, types.AgentTypeBot, types.BotKindAI, d.BotID, state.Status, state.ReviewPolicy, now, now).Error; err != nil {
			return d, err
		}
		// The bot registry records its agent, then the default bot is announced like any other bot.
		if err := s.db.Exec(`UPDATE bots SET agent_id = (SELECT id FROM agents WHERE tenant_id = ? AND bot_id = ?) WHERE tenant_id = ? AND id = ? AND agent_id IS NULL`,
			tenant, d.BotID, tenant, d.BotID).Error; err != nil {
			return d, err
		}
		// The default bot comes into being with its agent: announce it like any other bot.
		if err := emitBotChangedOn(s.db, tenant, d.BotID); err != nil {
			return d, err
		}
	}
	if d.TeamID == "" {
		if err := s.db.Exec(`INSERT INTO teams (id, tenant_id, name, is_default, created_at, updated_at)
			VALUES (?, ?, ?, true, ?, ?) ON CONFLICT (tenant_id) WHERE is_default DO NOTHING`,
			uuid.NewString(), tenant, types.DefaultTeamName, now, now).Error; err != nil {
			return d, err
		}
	}
	if d, err = s.defaults(tenant); err != nil {
		return d, err
	}
	if d.InboxID == "" {
		if d.BotAgentID == "" || d.TeamID == "" {
			return d, stderrors.New("agent defaults are incomplete")
		}
		// The inbox starts with the bot agent first exactly when the agent is active (reply mode not off).
		if err := s.db.Exec(`INSERT INTO inboxes (id, tenant_id, name, is_default, first_agent_id, fallback_team_id, created_at, updated_at)
			SELECT ?::uuid, ?, ?, true, CASE WHEN a.status = ? THEN a.id END, ?::uuid, ?::timestamptz, ?::timestamptz
			FROM agents a WHERE a.tenant_id = ? AND a.id = ?
			ON CONFLICT (tenant_id) WHERE is_default DO NOTHING`,
			uuid.NewString(), tenant, types.DefaultInboxName, types.AgentStatusActive, d.TeamID, now, now, tenant, d.BotAgentID).Error; err != nil {
			return d, err
		}
		if d, err = s.defaults(tenant); err != nil {
			return d, err
		}
	}
	if !d.complete() {
		return d, stderrors.New("agent defaults are incomplete")
	}
	return d, nil
}

// memberJoined makes the member's human agent active (creating it on first join, re-enabling it after a removal)
// and puts the member in the default team (team_agents and, from EPIC-013 R2, team_members).
func (s agentSync) memberJoined(tenant, user string) error {
	d, err := s.ensureDefaults(tenant)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := s.db.Exec(`INSERT INTO agents (id, tenant_id, type, kind, member_id, status, review_policy, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT ON CONSTRAINT agents_tenant_member_key DO UPDATE SET status = EXCLUDED.status, updated_at = EXCLUDED.updated_at
		WHERE agents.status <> EXCLUDED.status`,
		uuid.NewString(), tenant, types.AgentTypeHuman, types.BotKindPerson, user, types.AgentStatusActive, types.ReviewPolicyNone, now, now).Error; err != nil {
		return err
	}
	if err := s.db.Exec(`INSERT INTO team_agents (tenant_id, team_id, agent_id, created_at)
		SELECT a.tenant_id, ?::uuid, a.id, ?::timestamptz FROM agents a WHERE a.tenant_id = ? AND a.member_id = ?
		ON CONFLICT DO NOTHING`, d.TeamID, now, tenant, user).Error; err != nil {
		return err
	}
	return s.db.Exec(`INSERT INTO team_members (tenant_id, team_id, member_id, created_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		tenant, d.TeamID, user, now).Error
}

// memberLeft takes a removed member out of every team of the tenant, in team_members and in team_agents, so the two
// stay equal (EPIC-013 R2). The caller removes the membership in the same transaction. No removal path calls it yet:
// the API has no member removal today; whichever adds one must call this.
func (s agentSync) memberLeft(tenant, user string) error {
	if err := s.db.Where("tenant_id = ? AND member_id = ?", tenant, user).Delete(&agentmodel.TeamMember{}).Error; err != nil {
		return err
	}
	return s.db.Exec(`DELETE FROM team_agents ta USING agents a
		WHERE ta.tenant_id = ? AND a.tenant_id = ta.tenant_id AND a.id = ta.agent_id AND a.member_id = ?`, tenant, user).Error
}

// connectionAdded puts a new channel connection in the tenant's default inbox; a connection already in an inbox
// stays where it is.
func (s agentSync) connectionAdded(tenant, connection string) error {
	d, err := s.ensureDefaults(tenant)
	if err != nil {
		return err
	}
	return s.db.Exec(`INSERT INTO inbox_connections (tenant_id, inbox_id, connection_id, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (connection_id) DO NOTHING`, tenant, d.InboxID, connection, time.Now().UTC()).Error
}

// connectionDisconnected takes a disconnected connection out of its inbox. Reconnecting creates a new connection.
func (s agentSync) connectionDisconnected(tenant, connection string) error {
	return s.db.Where("tenant_id = ? AND connection_id = ?", tenant, connection).Delete(&agentmodel.InboxConnection{}).Error
}

// applyBotState sets the default bot agent's status and review policy and puts it first on the default inbox, or
// takes the default inbox's bot off (whichever bot the owner put there: the reply mode controls the default inbox,
// P7b).
func (s agentSync) applyBotState(tenant string, state types.BotAgentState) error {
	d, err := s.ensureDefaults(tenant)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if err := s.db.Model(&agentmodel.Agent{}).
		Where("tenant_id = ? AND id = ? AND (status <> ? OR review_policy <> ?)", tenant, d.BotAgentID, state.Status, state.ReviewPolicy).
		Updates(map[string]any{"status": state.Status, "review_policy": state.ReviewPolicy, "updated_at": now}).Error; err != nil {
		return err
	}
	inbox := s.db.Model(&agentmodel.Inbox{}).Where("tenant_id = ? AND id = ?", tenant, d.InboxID)
	if state.FirstOnInbox {
		return inbox.Where("first_agent_id IS DISTINCT FROM ?", d.BotAgentID).
			Updates(map[string]any{"first_agent_id": d.BotAgentID, "updated_at": now}).Error
	}
	return inbox.Where("first_agent_id IS NOT NULL").
		Updates(map[string]any{"first_agent_id": nil, "updated_at": now}).Error
}

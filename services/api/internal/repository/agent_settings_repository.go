package repository

import (
	"context"
	"database/sql"
	stderrors "errors"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	agentmap "github.com/TruongHoang2004/Hexta/services/api/internal/mapper/agent/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/agentmodel"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Routing settings (EPIC-013): agents (a bot agent with its AI bot, or a team agent), the connections' agents, teams
// and the AI bot settings. Every write here runs inside the agent settings transaction, which holds the
// default agent's row lock (LockDefaultAgent), the lock every routing rule change takes first.

// botListLimit bounds the bot list (a tenant's AI bots).
const botListLimit = 100

const botListSQL = `SELECT b.id, b.tenant_id, b.name, b.is_default, a.id AS agent_id, a.status, a.review_policy, b.auto_send_answers, b.auto_send_written_answers, b.created_at, b.updated_at
	FROM bots b JOIN agents a ON a.tenant_id = b.tenant_id AND a.bot_id = b.id
	WHERE b.tenant_id = ? AND a.kind = 'bot'`

// readBots lists the tenant's AI bots (default first, then by creation), or the one bot id when it is not empty.
func readBots(ctx context.Context, db *gorm.DB, tenant, id string) ([]types.Bot, error) {
	query, args := botListSQL, []any{tenant}
	if id != "" {
		query, args = query+` AND b.id = ?`, append(args, id)
	}
	var rows []agentmap.BotRow
	if err := db.WithContext(ctx).Raw(query+` ORDER BY b.is_default DESC, b.created_at, b.id LIMIT ?`, append(args, botListLimit)...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	stats := map[string]types.AIAnswerStats{}
	if len(rows) > 0 {
		agents := make([]string, len(rows))
		for i, row := range rows {
			agents[i] = row.AgentID
		}
		var err error
		if stats, err = aiAnswerStatsByAgent(ctx, db, tenant, agents, time.Now().UTC()); err != nil {
			return nil, err
		}
	}
	result := make([]types.Bot, len(rows))
	for i, row := range rows {
		result[i] = agentmap.Bot(row, stats[row.AgentID])
	}
	return result, nil
}

// aiAnswerStatsSQL counts decided AI answers: reviewed and accepted since the window start for the bot agents named
// (all of the tenant's when agentFilter is false), auto-sent in the last 24 hours for the whole tenant (the daily cap
// is per tenant). Parameters: reviewedSince x2, agentFilter, agents, autoSince, tenant, the earliest of both times.
const aiAnswerStatsSQL = `SELECT bot_agent_id::text AS agent_id,
  count(*) FILTER (WHERE updated_at >= ? AND ((status = 'sent' AND edited IS NOT NULL) OR status = 'discarded')) AS reviewed,
  count(*) FILTER (WHERE updated_at >= ? AND status = 'sent' AND edited = false) AS accepted,
  count(*) FILTER (WHERE updated_at >= ? AND status = 'auto_sent') AS auto_sent
FROM messaging_reply_proposals
WHERE tenant_id = ? AND source = 'ai' AND route = 'answer' AND status IN ('sent', 'auto_sent', 'discarded') AND updated_at >= ?
GROUP BY bot_agent_id`

// aiAnswerStatsByAgent returns each named bot agent's readiness counts with the tenant's automatic answers of the
// last 24 hours (the per-tenant daily cap). Agents without answers are absent; their zero value is correct.
func aiAnswerStatsByAgent(ctx context.Context, db *gorm.DB, tenant string, agents []string, now time.Time) (map[string]types.AIAnswerStats, error) {
	reviewedSince, autoSince := now.Add(-types.AutoAnswerWindow), now.Add(-24*time.Hour)
	var rows []struct {
		AgentID                      *string
		Reviewed, Accepted, AutoSent int64
	}
	if err := db.WithContext(ctx).Raw(aiAnswerStatsSQL, reviewedSince, reviewedSince, autoSince, tenant, minTime(reviewedSince, autoSince)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	named := map[string]bool{}
	for _, agent := range agents {
		named[agent] = true
	}
	result := map[string]types.AIAnswerStats{}
	var autoSent int64
	for _, row := range rows {
		autoSent += row.AutoSent
		if row.AgentID != nil && named[*row.AgentID] {
			result[*row.AgentID] = types.AIAnswerStats{Reviewed: row.Reviewed, Accepted: row.Accepted}
		}
	}
	for _, agent := range agents {
		value := result[agent]
		value.AutoSent = autoSent
		result[agent] = value
	}
	return result, nil
}

// Bots lists the tenant's bots.
func (r *AgentRepository) Bots(ctx context.Context, tenant string) ([]types.Bot, *apperrors.Error) {
	bots, err := readBots(ctx, r.db, tenant, "")
	if err != nil {
		return nil, agentDBError(ctx, err)
	}
	return bots, nil
}

// Bot reads one AI bot of the tenant; a bot of another tenant is not found.
func (r *MessagingRepository) Bot(ctx context.Context, tenant, id string) (*types.Bot, *apperrors.Error) {
	bots, err := readBots(ctx, r.db, tenant, id)
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	if len(bots) == 0 {
		return nil, apperrors.ErrNotFound(ctx, "bot", "not found")
	}
	return &bots[0], nil
}

func agentState(enabled, reviewRequired bool) (status, policy string) {
	status, policy = types.AgentStatusDisabled, types.ReviewPolicyRequired
	if enabled {
		status = types.AgentStatusActive
	}
	if !reviewRequired {
		policy = types.ReviewPolicyNone
	}
	return status, policy
}

// SaveBot replaces an AI bot's name, its agent's state (enabled, review policy) and its AI answer opt-ins.
func (r *MessagingRepository) SaveBot(ctx context.Context, tenant, id string, input types.BotInput, now time.Time) *apperrors.Error {
	db := r.db.WithContext(ctx)
	result := db.Model(&agentmodel.Bot{}).Where("tenant_id = ? AND id = ?", tenant, id).
		Updates(map[string]any{"name": input.Name, "updated_at": now})
	if result.Error != nil {
		return salesDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrNotFound(ctx, "bot", "not found")
	}
	if input.AutoSendAnswers != nil && input.AutoSendWrittenAnswers != nil {
		if err := db.Model(&agentmodel.Bot{}).Where("tenant_id = ? AND id = ?", tenant, id).
			Updates(map[string]any{"auto_send_answers": *input.AutoSendAnswers, "auto_send_written_answers": *input.AutoSendWrittenAnswers}).Error; err != nil {
			return salesDBError(ctx, err)
		}
	}
	status, policy := agentState(input.Enabled, input.ReviewRequired)
	if err := db.Model(&agentmodel.Agent{}).Where("tenant_id = ? AND bot_id = ?", tenant, id).
		Updates(map[string]any{"name": input.Name, "status": status, "review_policy": policy, "updated_at": now}).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if err := r.emitBotChanged(ctx, tenant, id); err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// LockDefaultAgent repairs the tenant's agent defaults if needed and locks the default agent's row.
func (r *MessagingRepository) LockDefaultAgent(ctx context.Context, tenant string) (*types.Agent, *apperrors.Error) {
	if _, err := newAgentSync(ctx, r.db).ensureDefaults(tenant); err != nil {
		return nil, salesDBError(ctx, err)
	}
	var row agentmodel.Agent
	if err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND is_default", tenant).First(&row).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := agentmap.Agent(row)
	return &value, nil
}

// AgentCount counts the tenant's agents (for the per-tenant bound).
func (r *MessagingRepository) AgentCount(ctx context.Context, tenant string) (int64, *apperrors.Error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&agentmodel.Agent{}).Where("tenant_id = ?", tenant).Count(&count).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	return count, nil
}

// InsertTeamAgent creates a team agent of input.TeamID (validated by the service).
func (r *MessagingRepository) InsertTeamAgent(ctx context.Context, tenant string, input types.AgentInput, now time.Time) (string, *apperrors.Error) {
	id := uuid.NewString()
	if err := r.db.WithContext(ctx).Create(&agentmodel.Agent{ID: id, TenantID: tenant, Kind: types.AgentKindTeam,
		Status: types.AgentStatusActive, ReviewPolicy: types.ReviewPolicyNone, Name: input.Name, TeamID: input.TeamID,
		SessionInactivityMinutes: input.InactivityMinutes, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	return id, nil
}

// InsertBotAgent creates an AI bot and its bot agent (fallback team input.TeamID) and announces the bot.
func (r *MessagingRepository) InsertBotAgent(ctx context.Context, tenant string, input types.AgentInput, now time.Time) (string, *apperrors.Error) {
	db := r.db.WithContext(ctx)
	botID, agentID := uuid.NewString(), uuid.NewString()
	if err := db.Create(&agentmodel.Bot{ID: botID, TenantID: tenant, Name: input.Name, AgentID: &agentID, Settings: "{}",
		CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	status, policy := agentState(input.Enabled, input.ReviewRequired)
	if err := db.Create(&agentmodel.Agent{ID: agentID, TenantID: tenant, Kind: types.AgentKindBot, BotID: &botID,
		Status: status, ReviewPolicy: policy, Name: input.Name, TeamID: input.TeamID, SessionInactivityMinutes: input.InactivityMinutes,
		CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	if err := r.emitBotChanged(ctx, tenant, botID); err != nil {
		return "", salesDBError(ctx, err)
	}
	return agentID, nil
}

// SaveAgent replaces an agent's name, team and inactivity window; a bot agent also takes enabled and review,
// and its bot follows the name (and is announced).
func (r *MessagingRepository) SaveAgent(ctx context.Context, tenant, id string, input types.AgentInput, now time.Time) *apperrors.Error {
	db := r.db.WithContext(ctx)
	var row agentmodel.Agent
	if err := db.Where("tenant_id = ? AND id = ?", tenant, id).First(&row).Error; err != nil {
		return salesDBError(ctx, err)
	}
	changes := map[string]any{"name": input.Name, "team_id": input.TeamID, "session_inactivity_minutes": input.InactivityMinutes, "updated_at": now}
	if row.Kind == types.AgentKindBot {
		changes["status"], changes["review_policy"] = agentState(input.Enabled, input.ReviewRequired)
	}
	if err := db.Model(&agentmodel.Agent{}).Where("tenant_id = ? AND id = ?", tenant, id).Updates(changes).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if row.Kind != types.AgentKindBot || row.BotID == nil {
		return nil
	}
	if err := db.Model(&agentmodel.Bot{}).Where("tenant_id = ? AND id = ?", tenant, *row.BotID).Updates(map[string]any{"name": input.Name, "updated_at": now}).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if !input.Enabled || input.ReviewRequired {
		// The AI answer opt-ins apply only to an enabled bot without review; leaving that state clears them.
		if err := db.Model(&agentmodel.Bot{}).Where("tenant_id = ? AND id = ?", tenant, *row.BotID).
			Updates(map[string]any{"auto_send_answers": false, "auto_send_written_answers": false}).Error; err != nil {
			return salesDBError(ctx, err)
		}
	}
	if err := r.emitBotChanged(ctx, tenant, *row.BotID); err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// SetDefaultAgent moves the tenant's default flag to the agent.
func (r *MessagingRepository) SetDefaultAgent(ctx context.Context, tenant, id string, now time.Time) *apperrors.Error {
	db := r.db.WithContext(ctx)
	if err := db.Model(&agentmodel.Agent{}).Where("tenant_id = ? AND is_default AND id <> ?", tenant, id).
		Updates(map[string]any{"is_default": false, "updated_at": now}).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if err := db.Model(&agentmodel.Agent{}).Where("tenant_id = ? AND id = ?", tenant, id).Updates(map[string]any{"is_default": true, "updated_at": now}).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// LockConnection locks the connection row and returns its agent: its connection_agents row, else the default agent.
func (r *MessagingRepository) LockConnection(ctx context.Context, tenant, connection string) (string, bool, *apperrors.Error) {
	var ids []string
	if err := r.db.WithContext(ctx).Raw(`SELECT id FROM messaging_connections WHERE tenant_id = ? AND id = ? FOR UPDATE`, tenant, connection).
		Scan(&ids).Error; err != nil {
		return "", false, salesDBError(ctx, err)
	}
	if len(ids) == 0 {
		return "", false, nil
	}
	var agents []sql.NullString
	if err := r.db.WithContext(ctx).Raw(`SELECT COALESCE((SELECT agent_id FROM connection_agents WHERE tenant_id = ? AND connection_id = ?), `+defaultAgentIDSQL+`)::text`,
		tenant, connection, tenant).Scan(&agents).Error; err != nil {
		return "", false, salesDBError(ctx, err)
	}
	if len(agents) == 0 || !agents[0].Valid {
		return "", true, nil
	}
	return agents[0].String, true, nil
}

// SetConnectionAgent points a connection of the tenant at an agent.
func (r *MessagingRepository) SetConnectionAgent(ctx context.Context, tenant, connection, agentID string, now time.Time) *apperrors.Error {
	row := agentmodel.ConnectionAgent{ConnectionID: connection, TenantID: tenant, AgentID: agentID, CreatedAt: now, UpdatedAt: now}
	if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "connection_id"}},
		DoUpdates: clause.Assignments(map[string]any{"agent_id": agentID, "updated_at": now})}).Create(&row).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// Team reads one team of the tenant with its members' user IDs, ordered; another tenant's team is not found.
func (r *MessagingRepository) Team(ctx context.Context, tenant, id string) (*types.Team, *apperrors.Error) {
	var row agentmodel.Team
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.ErrNotFound(ctx, "team", "not found")
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	var members []string
	if err := r.db.WithContext(ctx).Model(&agentmodel.TeamMember{}).Where("tenant_id = ? AND team_id = ?", tenant, id).
		Order("member_id").Pluck("member_id", &members).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := agentmap.Team(row, members)
	return &value, nil
}

// TeamCount counts the tenant's teams.
func (r *MessagingRepository) TeamCount(ctx context.Context, tenant string) (int64, *apperrors.Error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&agentmodel.Team{}).Where("tenant_id = ?", tenant).Count(&count).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	return count, nil
}

// InsertTeam creates a non-default team with its members (the input is validated).
func (r *MessagingRepository) InsertTeam(ctx context.Context, tenant string, input types.TeamInput, now time.Time) (string, *apperrors.Error) {
	id := uuid.NewString()
	if err := r.db.WithContext(ctx).Create(&agentmodel.Team{ID: id, TenantID: tenant, Name: input.Name, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	return id, r.replaceTeamMembers(ctx, tenant, id, input, now)
}

// SaveTeam replaces a team's name and members.
func (r *MessagingRepository) SaveTeam(ctx context.Context, tenant, id string, input types.TeamInput, now time.Time) *apperrors.Error {
	result := r.db.WithContext(ctx).Model(&agentmodel.Team{}).Where("tenant_id = ? AND id = ?", tenant, id).Updates(map[string]any{"name": input.Name, "updated_at": now})
	if result.Error != nil {
		return salesDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrNotFound(ctx, "team", "not found")
	}
	return r.replaceTeamMembers(ctx, tenant, id, input, now)
}

// replaceTeamMembers makes the team's members exactly the input's.
func (r *MessagingRepository) replaceTeamMembers(ctx context.Context, tenant, team string, input types.TeamInput, now time.Time) *apperrors.Error {
	db := r.db.WithContext(ctx)
	if err := db.Where("tenant_id = ? AND team_id = ? AND member_id NOT IN ?", tenant, team, input.MemberIDs).Delete(&agentmodel.TeamMember{}).Error; err != nil {
		return salesDBError(ctx, err)
	}
	for _, member := range input.MemberIDs {
		if err := db.Exec(`INSERT INTO team_members (tenant_id, team_id, member_id, created_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			tenant, team, member, now).Error; err != nil {
			return salesDBError(ctx, err)
		}
	}
	return nil
}

// CurrentMembers returns which of the user IDs are current members of the tenant, ordered: the people a team may
// hold.
func (r *MessagingRepository) CurrentMembers(ctx context.Context, tenant string, members []string) ([]string, *apperrors.Error) {
	found := []string{}
	if len(members) == 0 {
		return found, nil
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT m.user_id FROM tenant_members m WHERE m.tenant_id = ? AND m.user_id IN ? ORDER BY m.user_id`,
		tenant, members).Scan(&found).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	return found, nil
}

// Agent reads one agent of the tenant; nil when the tenant has no such agent.
func (r *MessagingRepository) Agent(ctx context.Context, tenant, id string) (*types.Agent, *apperrors.Error) {
	var row agentmodel.Agent
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := agentmap.Agent(row)
	return &value, nil
}

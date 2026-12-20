package repository

import (
	"context"
	"database/sql"
	stderrors "errors"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	agentmap "github.com/TruongHoang2004/Hexta/services/api/internal/mapper/agent/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/agentmodel"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Routing settings (EPIC-013 R3): routing agents (a bot agent with its AI bot, or a team agent), the connections'
// agents, teams and the AI bot settings. Every write here runs inside the agent settings transaction, which holds the
// default agent's row lock (LockDefaultAgent), the lock every routing rule change takes first.

// botListLimit bounds the bot list (a tenant's AI bots plus legacy script and team bots until R7).
const botListLimit = 100

const botListSQL = `SELECT b.id, b.tenant_id, b.name, b.brain, a.kind, b.team_id, b.is_default, a.id AS agent_id, a.status, a.review_policy, b.auto_send_answers, b.auto_send_written_answers, b.created_at, b.updated_at
	FROM bots b JOIN agents a ON a.tenant_id = b.tenant_id AND a.bot_id = b.id
	WHERE b.tenant_id = ? AND b.brain = 'ai' AND a.type = 'bot'`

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

// Bot reads one AI bot of the tenant; a bot of another tenant (or a legacy script or team bot) is not found.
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
	result := db.Model(&agentmodel.Bot{}).Where("tenant_id = ? AND id = ? AND brain = ?", tenant, id, types.BotBrainAI).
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

// RoutingAgentCount counts the tenant's bot and team agents (for the per-tenant bound).
func (r *MessagingRepository) RoutingAgentCount(ctx context.Context, tenant string) (int64, *apperrors.Error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&agentmodel.Agent{}).Where("tenant_id = ? AND type IN ?", tenant, []string{types.AgentTypeBot, types.AgentTypeTeam}).
		Count(&count).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	return count, nil
}

// InsertTeamAgent creates a team agent of input.TeamID (validated by the service).
func (r *MessagingRepository) InsertTeamAgent(ctx context.Context, tenant string, input types.AgentInput, now time.Time) (string, *apperrors.Error) {
	id := uuid.NewString()
	if err := r.db.WithContext(ctx).Create(&agentmodel.Agent{ID: id, TenantID: tenant, Type: types.AgentTypeTeam, Kind: types.AgentKindTeam,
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
	if err := db.Create(&agentmodel.Bot{ID: botID, TenantID: tenant, Brain: types.BotBrainAI, Name: input.Name, AgentID: &agentID, Settings: "{}",
		CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	status, policy := agentState(input.Enabled, input.ReviewRequired)
	if err := db.Create(&agentmodel.Agent{ID: agentID, TenantID: tenant, Type: types.AgentTypeBot, Kind: types.BotKindAI, BotID: &botID,
		Status: status, ReviewPolicy: policy, Name: input.Name, TeamID: input.TeamID, SessionInactivityMinutes: input.InactivityMinutes,
		CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	if err := r.emitBotChanged(ctx, tenant, botID); err != nil {
		return "", salesDBError(ctx, err)
	}
	return agentID, nil
}

// SaveAgent replaces a routing agent's name, team and inactivity window; a bot agent also takes enabled and review,
// and its bot follows the name (and is announced).
func (r *MessagingRepository) SaveAgent(ctx context.Context, tenant, id string, input types.AgentInput, now time.Time) *apperrors.Error {
	db := r.db.WithContext(ctx)
	var row agentmodel.Agent
	if err := db.Where("tenant_id = ? AND id = ?", tenant, id).First(&row).Error; err != nil {
		return salesDBError(ctx, err)
	}
	changes := map[string]any{"name": input.Name, "team_id": input.TeamID, "session_inactivity_minutes": input.InactivityMinutes, "updated_at": now}
	if row.Type == types.AgentTypeBot {
		changes["status"], changes["review_policy"] = agentState(input.Enabled, input.ReviewRequired)
	}
	if err := db.Model(&agentmodel.Agent{}).Where("tenant_id = ? AND id = ?", tenant, id).Updates(changes).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if row.Type != types.AgentTypeBot || row.BotID == nil {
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

// realignTurnsSQL recomputes, with the same mapping as turnAssignmentColumns, the bot of every bot-handled open turn
// and the team of every other open turn of one connection's threads, and updates the turns whose stored values
// differ. It returns the changed turns with their assignment before and after. Parameters: tenant, connection, then
// threadBotAgentSQL's and threadTeamSQL's parameters are inlined through the joins below.
const realignTurnsSQL = `WITH routing AS (
	SELECT th.tenant_id, th.id AS thread_id, COALESCE(ca.agent_id, d.id) AS agent_id
	FROM messaging_threads th
	LEFT JOIN connection_agents ca ON ca.tenant_id = th.tenant_id AND ca.connection_id = th.connection_id
	LEFT JOIN agents d ON d.tenant_id = th.tenant_id AND d.is_default
	WHERE th.tenant_id = ? AND th.connection_id = CAST(? AS uuid)
), target AS (
	SELECT t.tenant_id, t.id, t.assignee_agent_id AS old_agent,
		CASE WHEN t.control = 'system' AND t.assignee_id IS NULL AND NOT t.needs_human
			THEN COALESCE(CASE WHEN ra.type = 'bot' THEN ra.id END, ba.id) ELSE t.assignee_agent_id END AS new_agent,
		CASE WHEN t.control = 'system' AND t.assignee_id IS NULL AND NOT t.needs_human THEN NULL ELSE ra.team_id END AS new_team
	FROM messaging_turns t
	JOIN routing ro ON ro.tenant_id = t.tenant_id AND ro.thread_id = t.thread_id
	LEFT JOIN agents ra ON ra.tenant_id = t.tenant_id AND ra.id = ro.agent_id
	LEFT JOIN bots b ON b.tenant_id = t.tenant_id AND b.is_default
	LEFT JOIN agents ba ON ba.tenant_id = t.tenant_id AND ba.bot_id = b.id
	WHERE t.lifecycle = 'open'
)
UPDATE messaging_turns t SET assignee_agent_id = target.new_agent, team_id = target.new_team
FROM target
WHERE t.tenant_id = target.tenant_id AND t.id = target.id
	AND (t.assignee_agent_id IS DISTINCT FROM target.new_agent OR t.team_id IS DISTINCT FROM target.new_team)
RETURNING t.id, t.thread_id, t.lifecycle, t.version, target.old_agent::text AS old_agent, t.assignee_agent_id::text AS assignee_agent_id,
	t.team_id::text AS team_id`

// RealignTurns brings the dual-written bot and team of the open turns of one connection's threads in line with the
// connection's current agent, after its agent changed (until R4 makes a new agent start new threads). Only the
// derived agent-model columns change (no turn version bump: control and the legacy fields are untouched); a
// bot-handled open turn whose bot changed emits conversation.transferred. The caller holds the connection row lock.
func (r *MessagingRepository) RealignTurns(ctx context.Context, tenant, connection string) (int, *apperrors.Error) {
	var rows []struct {
		ID, ThreadID, Lifecycle           string
		Version                           int64
		OldAgent, AssigneeAgentID, TeamID *string
	}
	if err := r.db.WithContext(ctx).Raw(realignTurnsSQL, tenant, connection).Scan(&rows).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	for _, row := range rows {
		r.markConversation(tenant, row.ThreadID)
		if sameID(row.OldAgent, row.AssigneeAgentID) {
			continue
		}
		if err := r.queueAgentEvent(ctx, agent.AgentEvent{Meta: events.NewMeta(tenant, "", time.Now()), EventType: agent.EventConversationTransferred,
			TurnID: row.ID, ThreadID: row.ThreadID, TurnVersion: row.Version, AssigneeAgentID: row.AssigneeAgentID, TeamID: row.TeamID}); err != nil {
			return 0, err
		}
	}
	return len(rows), nil
}

// Team reads one team of the tenant with its members (agent IDs and user IDs, each ordered); another tenant's team is
// not found.
func (r *MessagingRepository) Team(ctx context.Context, tenant, id string) (*types.Team, *apperrors.Error) {
	var row agentmodel.Team
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.ErrNotFound(ctx, "team", "not found")
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	var agents, members []string
	if err := r.db.WithContext(ctx).Model(&agentmodel.TeamAgent{}).Where("tenant_id = ? AND team_id = ?", tenant, id).
		Order("agent_id").Pluck("agent_id", &agents).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	if err := r.db.WithContext(ctx).Model(&agentmodel.TeamMember{}).Where("tenant_id = ? AND team_id = ?", tenant, id).
		Order("member_id").Pluck("member_id", &members).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := agentmap.Team(row, agents, members)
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

// InsertTeam creates a non-default team with its members (both team_agents and team_members; the input is validated).
func (r *MessagingRepository) InsertTeam(ctx context.Context, tenant string, input types.TeamInput, now time.Time) (string, *apperrors.Error) {
	id := uuid.NewString()
	if err := r.db.WithContext(ctx).Create(&agentmodel.Team{ID: id, TenantID: tenant, Name: input.Name, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	return id, r.replaceTeamMembers(ctx, tenant, id, input, now)
}

// SaveTeam replaces a team's name and members (both tables).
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

// replaceTeamMembers makes the team's members exactly the input's, in team_agents (agent IDs, kept until EPIC-013 R7)
// and team_members (user IDs, R2) together, so the two tables name the same people.
func (r *MessagingRepository) replaceTeamMembers(ctx context.Context, tenant, team string, input types.TeamInput, now time.Time) *apperrors.Error {
	db := r.db.WithContext(ctx)
	if err := db.Where("tenant_id = ? AND team_id = ? AND agent_id NOT IN ?", tenant, team, input.AgentIDs).Delete(&agentmodel.TeamAgent{}).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if err := db.Where("tenant_id = ? AND team_id = ? AND member_id NOT IN ?", tenant, team, input.MemberIDs).Delete(&agentmodel.TeamMember{}).Error; err != nil {
		return salesDBError(ctx, err)
	}
	for _, agent := range input.AgentIDs {
		if err := db.Exec(`INSERT INTO team_agents (tenant_id, team_id, agent_id, created_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			tenant, team, agent, now).Error; err != nil {
			return salesDBError(ctx, err)
		}
	}
	for _, member := range input.MemberIDs {
		if err := db.Exec(`INSERT INTO team_members (tenant_id, team_id, member_id, created_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
			tenant, team, member, now).Error; err != nil {
			return salesDBError(ctx, err)
		}
	}
	return nil
}

// ActiveTeamMembers returns the tenant's current members with an active human agent whose user ID is in members or
// whose agent ID is in agents, ordered by user ID: the people a team may hold.
func (r *MessagingRepository) ActiveTeamMembers(ctx context.Context, tenant string, members, agents []string) ([]types.TeamMemberRef, *apperrors.Error) {
	refs := []types.TeamMemberRef{}
	if len(members) == 0 && len(agents) == 0 {
		return refs, nil
	}
	if members == nil {
		members = []string{}
	}
	if agents == nil {
		agents = []string{}
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT a.member_id, a.id AS agent_id FROM agents a
		WHERE a.tenant_id = ? AND a.kind = ? AND a.status = ? AND a.member_id IS NOT NULL
			AND (a.member_id IN ? OR a.id::text IN ?)
			AND EXISTS (SELECT 1 FROM tenant_members m WHERE m.tenant_id = a.tenant_id AND m.user_id = a.member_id)
		ORDER BY a.member_id`, tenant, types.BotKindPerson, types.AgentStatusActive, append(members, ""), append(agents, "")).Scan(&refs).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	return refs, nil
}

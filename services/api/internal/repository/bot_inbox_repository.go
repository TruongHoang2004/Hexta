package repository

import (
	"context"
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
)

// Multiple bots and inbox settings (agent conversation migration P7b, owner decisions Q4 and Q7). A tenant has many
// bots, each with one bot agent; each inbox names the bot that replies on its channels through first_agent_id.
// Every write here runs inside the reply settings transaction, which holds the tenant's settings row lock (the lock
// every routing rule change takes first).

const botListSQL = `SELECT b.id, b.tenant_id, b.name, b.brain, a.kind, b.team_id, b.is_default, a.id AS agent_id, a.status, a.review_policy, b.auto_send_answers, b.auto_send_written_answers, b.created_at, b.updated_at
	FROM bots b JOIN agents a ON a.tenant_id = b.tenant_id AND a.bot_id = b.id
	WHERE b.tenant_id = ?`

// readBots lists the tenant's bots (default first, then by creation) with the inboxes each one serves, or the one
// bot id when it is not empty.
func readBots(ctx context.Context, db *gorm.DB, tenant, id string) ([]types.Bot, error) {
	query, args := botListSQL, []any{tenant}
	if id != "" {
		query, args = query+` AND b.id = ?`, append(args, id)
	}
	var rows []agentmap.BotRow
	if err := db.WithContext(ctx).Raw(query+` ORDER BY b.is_default DESC, b.created_at, b.id LIMIT ?`, append(args, types.BotListLimit)...).Scan(&rows).Error; err != nil {
		return nil, err
	}
	inboxes := map[string][]string{}
	stats := map[string]types.AIAnswerStats{}
	if len(rows) > 0 {
		agents := make([]string, len(rows))
		for i, row := range rows {
			agents[i] = row.AgentID
		}
		var links []struct{ ID, FirstAgentID string }
		if err := db.WithContext(ctx).Raw(`SELECT id, first_agent_id FROM inboxes WHERE tenant_id = ? AND first_agent_id IN ? ORDER BY is_default DESC, name, id`,
			tenant, agents).Scan(&links).Error; err != nil {
			return nil, err
		}
		for _, link := range links {
			inboxes[link.FirstAgentID] = append(inboxes[link.FirstAgentID], link.ID)
		}
		var err error
		if stats, err = aiAnswerStatsByAgent(ctx, db, tenant, agents, time.Now().UTC()); err != nil {
			return nil, err
		}
	}
	result := make([]types.Bot, len(rows))
	for i, row := range rows {
		result[i] = agentmap.Bot(row, inboxes[row.AgentID], stats[row.AgentID])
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

// Bot reads one bot of the tenant; a bot of another tenant is not found.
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

// BotCount counts the tenant's bots (for the per-tenant bound).
func (r *MessagingRepository) BotCount(ctx context.Context, tenant string) (int64, *apperrors.Error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&agentmodel.Bot{}).Where("tenant_id = ?", tenant).Count(&count).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	return count, nil
}

func botAgentState(input types.BotInput) (status, policy string) {
	status, policy = types.AgentStatusDisabled, types.ReviewPolicyRequired
	if input.Enabled {
		status = types.AgentStatusActive
	}
	if !input.ReviewRequired {
		policy = types.ReviewPolicyNone
	}
	return status, policy
}

// InsertBot creates a non-default bot with its bot agent.
func (r *MessagingRepository) InsertBot(ctx context.Context, tenant string, input types.BotInput, now time.Time) (string, *apperrors.Error) {
	id := uuid.NewString()
	db := r.db.WithContext(ctx)
	var team *string
	if input.TeamID != "" {
		team = &input.TeamID
	}
	agentID := uuid.NewString()
	if err := db.Create(&agentmodel.Bot{ID: id, TenantID: tenant, Brain: input.Brain, Name: input.Name, TeamID: team, AgentID: &agentID, Settings: "{}", CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	status, policy := botAgentState(input)
	if err := db.Create(&agentmodel.Agent{ID: agentID, TenantID: tenant, Type: types.AgentTypeBot, Kind: input.Brain, BotID: &id, Status: status, ReviewPolicy: policy,
		CreatedAt: now, UpdatedAt: now}).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	if err := r.emitBotChanged(ctx, tenant, id); err != nil {
		return "", salesDBError(ctx, err)
	}
	return id, nil
}

// SaveBot replaces a bot's name and its agent's state (enabled, review policy).
func (r *MessagingRepository) SaveBot(ctx context.Context, tenant, id string, input types.BotInput, now time.Time) *apperrors.Error {
	db := r.db.WithContext(ctx)
	changes := map[string]any{"name": input.Name, "updated_at": now}
	if input.TeamID != "" {
		// Only a team bot has a team (bots_team_check); the service refuses a team for any other bot.
		changes["team_id"] = input.TeamID
	}
	result := db.Model(&agentmodel.Bot{}).Where("tenant_id = ? AND id = ?", tenant, id).Updates(changes)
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
	status, policy := botAgentState(input)
	if err := db.Model(&agentmodel.Agent{}).Where("tenant_id = ? AND bot_id = ? AND (status <> ? OR review_policy <> ?)", tenant, id, status, policy).
		Updates(map[string]any{"status": status, "review_policy": policy, "updated_at": now}).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if err := r.emitBotChanged(ctx, tenant, id); err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// SaveBotAutoAnswers sets the AI answer opt-ins of the bot whose agent is agent (the reply-mode facade's bot). A bot
// that is not an AI bot keeps none.
func (r *MessagingRepository) SaveBotAutoAnswers(ctx context.Context, tenant, agent string, answers, written bool) *apperrors.Error {
	if err := r.db.WithContext(ctx).Model(&agentmodel.Bot{}).
		Where("tenant_id = ? AND brain = ? AND id = (SELECT bot_id FROM agents WHERE tenant_id = ? AND id = ?)", tenant, types.BotBrainAI, tenant, agent).
		Updates(map[string]any{"auto_send_answers": answers, "auto_send_written_answers": written}).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// DefaultBotAgentID returns the agent of the tenant's default bot (empty without one).
func (r *MessagingRepository) DefaultBotAgentID(ctx context.Context, tenant string) (string, *apperrors.Error) {
	var ids []string
	if err := r.db.WithContext(ctx).Raw(`SELECT a.id FROM bots b JOIN agents a ON a.tenant_id = b.tenant_id AND a.bot_id = b.id
		WHERE b.tenant_id = ? AND b.is_default`, tenant).Scan(&ids).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	if len(ids) == 0 {
		return "", nil
	}
	return ids[0], nil
}

// InsertInbox creates a non-default inbox without connections.
func (r *MessagingRepository) InsertInbox(ctx context.Context, tenant string, input types.InboxInput, firstAgent *string, now time.Time) (string, *apperrors.Error) {
	id := uuid.NewString()
	row := agentmodel.Inbox{ID: id, TenantID: tenant, Name: input.Name, FirstAgentID: firstAgent, FallbackTeamID: input.FallbackTeamID,
		TurnInactivityMinutes: input.InactivityMinutes, CreatedAt: now, UpdatedAt: now}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return "", salesDBError(ctx, err)
	}
	return id, nil
}

// SaveInbox replaces an inbox's name, bot (first agent), fallback team and inactivity window.
func (r *MessagingRepository) SaveInbox(ctx context.Context, tenant, id string, input types.InboxInput, firstAgent *string, now time.Time) *apperrors.Error {
	result := r.db.WithContext(ctx).Model(&agentmodel.Inbox{}).Where("tenant_id = ? AND id = ?", tenant, id).
		Updates(map[string]any{"name": input.Name, "first_agent_id": firstAgent, "fallback_team_id": input.FallbackTeamID,
			"turn_inactivity_minutes": input.InactivityMinutes, "updated_at": now})
	if result.Error != nil {
		return salesDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrNotFound(ctx, "inbox", "not found")
	}
	return nil
}

// ConnectionInbox returns the inbox holding a connection of the tenant; ok is false when the connection is not in an
// inbox (it was disconnected) or does not belong to the tenant.
func (r *MessagingRepository) ConnectionInbox(ctx context.Context, tenant, connection string) (string, bool, *apperrors.Error) {
	var link agentmodel.InboxConnection
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND connection_id = ?", tenant, connection).First(&link).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, salesDBError(ctx, err)
	}
	return link.InboxID, true, nil
}

// MoveConnection puts a connection that is in an inbox into another inbox of the tenant.
func (r *MessagingRepository) MoveConnection(ctx context.Context, tenant, connection, inbox string) *apperrors.Error {
	if err := r.db.WithContext(ctx).Model(&agentmodel.InboxConnection{}).Where("tenant_id = ? AND connection_id = ?", tenant, connection).
		Update("inbox_id", inbox).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// realignTurnsSQL recomputes, with the same mapping as turnAssignmentColumns, the inbox of every turn and the bot of
// every bot-handled open turn in scope, and updates the turns whose stored values differ. It returns the changed open
// turns with their assignment before and after. Parameters: tenant, inbox ID (or NULL), connection ID (or NULL).
const realignTurnsSQL = `WITH target AS (
	SELECT t.tenant_id, t.id, t.assignee_agent_id AS old_agent,
		COALESCE(ic.inbox_id, di.id) AS new_inbox,
		CASE WHEN t.lifecycle = 'open' AND t.control = 'system' AND t.assignee_id IS NULL AND NOT t.needs_human
			THEN COALESCE(ia.id, ba.id) ELSE t.assignee_agent_id END AS new_agent
	FROM messaging_turns t
	JOIN messaging_threads th ON th.tenant_id = t.tenant_id AND th.id = t.thread_id
	LEFT JOIN inbox_connections ic ON ic.tenant_id = th.tenant_id AND ic.connection_id = th.connection_id
	LEFT JOIN inboxes di ON di.tenant_id = t.tenant_id AND di.is_default
	LEFT JOIN inboxes wi ON wi.tenant_id = t.tenant_id AND wi.id = COALESCE(ic.inbox_id, di.id)
	LEFT JOIN agents ia ON ia.tenant_id = t.tenant_id AND ia.id = wi.first_agent_id AND ia.type = 'bot'
	LEFT JOIN bots b ON b.tenant_id = t.tenant_id AND b.is_default
	LEFT JOIN agents ba ON ba.tenant_id = t.tenant_id AND ba.bot_id = b.id
	WHERE t.tenant_id = ? AND (t.inbox_id = CAST(? AS uuid) OR th.connection_id = CAST(? AS uuid))
)
UPDATE messaging_turns t SET inbox_id = target.new_inbox, assignee_agent_id = target.new_agent
FROM target
WHERE t.tenant_id = target.tenant_id AND t.id = target.id
	AND (t.inbox_id IS DISTINCT FROM target.new_inbox OR t.assignee_agent_id IS DISTINCT FROM target.new_agent)
RETURNING t.id, t.thread_id, t.lifecycle, t.version, target.old_agent::text AS old_agent, t.assignee_agent_id::text AS assignee_agent_id,
	t.team_id::text AS team_id`

// RealignTurns brings the dual-written inbox and bot of the turns of one inbox (inbox not empty) or of one connection's
// threads (connection not empty) in line with the current inbox settings, after an inbox's bot changed or a
// connection moved. Only the derived agent-model columns change (no turn version bump: control and the legacy fields
// are untouched); a bot-handled open turn whose bot changed emits conversation.transferred. The caller holds the
// settings row lock; the turn rows are locked by the update.
func (r *MessagingRepository) RealignTurns(ctx context.Context, tenant, inbox, connection string) (int, *apperrors.Error) {
	var inboxArg, connectionArg any
	if inbox != "" {
		inboxArg = inbox
	}
	if connection != "" {
		connectionArg = connection
	}
	var rows []struct {
		ID, ThreadID, Lifecycle           string
		Version                           int64
		OldAgent, AssigneeAgentID, TeamID *string
	}
	if err := r.db.WithContext(ctx).Raw(realignTurnsSQL, tenant, inboxArg, connectionArg).Scan(&rows).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	for _, row := range rows {
		if row.Lifecycle != types.TurnOpen || sameID(row.OldAgent, row.AssigneeAgentID) {
			continue
		}
		r.markConversation(tenant, row.ThreadID)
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

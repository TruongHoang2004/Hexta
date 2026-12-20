package repository

import (
	"context"
	stderrors "errors"
	"strings"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/outbox"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/persistencemap"
	replymap "github.com/TruongHoang2004/Hexta/services/api/internal/mapper/reply/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/replymodel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ReplySettingsStore persists the tenant's bot reply settings and the default inbox routing rule they are a facade
// over (agent conversation P4). Authorization stays in the service.
type ReplySettingsStore interface {
	WithinReplySettings(context.Context, func(ReplySettingsStore) *apperrors.Error) *apperrors.Error
	Scope(context.Context, string, string) (types.MessagingScope, *apperrors.Error)
	// ReplySettings reads the settings row (lock=true takes its row lock, which serializes every routing rule change).
	ReplySettings(context.Context, string, bool) (types.ReplySettings, *apperrors.Error)
	// DefaultInboxRouting is the routing rule of the tenant's default inbox; the reply mode is derived from it.
	DefaultInboxRouting(ctx context.Context, tenant string) (types.InboxRouting, *apperrors.Error)
	Inbox(ctx context.Context, tenant, id string) (*types.Inbox, *apperrors.Error)
	TeamExists(ctx context.Context, tenant, id string) (bool, *apperrors.Error)
	// Bots and inbox settings (P7b). See bot_inbox_repository.go.
	Bot(ctx context.Context, tenant, id string) (*types.Bot, *apperrors.Error)
	// PlaybookTestsGate reports, for a bot with a published playbook, whether that content passed the bot's test cases
	// (owner decision B7); gated is false for a bot without a published playbook.
	PlaybookTestsGate(ctx context.Context, tenant, botAgent string) (gated, passing bool, err *apperrors.Error)
	// Teams (owner decision 2026-12-06): a team bot's team of one or more members.
	Team(ctx context.Context, tenant, id string) (*types.Team, *apperrors.Error)
	TeamCount(ctx context.Context, tenant string) (int64, *apperrors.Error)
	InsertTeam(ctx context.Context, tenant string, input types.TeamInput, now time.Time) (string, *apperrors.Error)
	SaveTeam(ctx context.Context, tenant, id string, input types.TeamInput, now time.Time) *apperrors.Error
	// ActiveTeamMembers returns the tenant's current members with an active human agent named by user ID (members) or
	// by agent ID (agents): the people a team may hold.
	ActiveTeamMembers(ctx context.Context, tenant string, members, agents []string) ([]types.TeamMemberRef, *apperrors.Error)
	// Agent reads one agent of the tenant (any kind); nil when there is none.
	Agent(ctx context.Context, tenant, id string) (*types.Agent, *apperrors.Error)
	BotCount(ctx context.Context, tenant string) (int64, *apperrors.Error)
	InsertBot(ctx context.Context, tenant string, input types.BotInput, now time.Time) (string, *apperrors.Error)
	SaveBot(ctx context.Context, tenant, id string, input types.BotInput, now time.Time) *apperrors.Error
	InsertInbox(ctx context.Context, tenant string, input types.InboxInput, firstAgent *string, now time.Time) (string, *apperrors.Error)
	SaveInbox(ctx context.Context, tenant, id string, input types.InboxInput, firstAgent *string, now time.Time) *apperrors.Error
	ConnectionInbox(ctx context.Context, tenant, connection string) (string, bool, *apperrors.Error)
	MoveConnection(ctx context.Context, tenant, connection, inbox string) *apperrors.Error
	RealignTurns(ctx context.Context, tenant, inbox, connection string) (int, *apperrors.Error)
	// SaveReplySettings inserts the first row (create) or updates the row whose version is value.Version-1.
	SaveReplySettings(context.Context, types.ReplySettings, bool) *apperrors.Error
	// SyncBotAgent applies the reply mode to the tenant's default bot agent and default inbox (the routing source of
	// truth since P4).
	SyncBotAgent(ctx context.Context, tenant string, state types.BotAgentState) *apperrors.Error
	// AIAnswerStats counts the tenant's staff-reviewed AI answers since the first time and bot-sent ones since the
	// second.
	AIAnswerStats(context.Context, string, string, time.Time, time.Time) (types.AIAnswerStats, *apperrors.Error)
	SaveBotAutoAnswers(context.Context, string, string, bool, bool) *apperrors.Error
	DefaultBotAgentID(context.Context, string) (string, *apperrors.Error)
	Audit(context.Context, string, string, string, string, string, any) *apperrors.Error
}

// ReplyRouterStore is the persistence used by the reply router job. Reads outside Within take no locks; every
// decision is rechecked under the thread lock inside Within.
type ReplyRouterStore interface {
	MessagingStore
	// WakeBotDecision makes a bot worker's waiting AI run due now (the callback also serves runtime v2, P8d).
	WakeBotDecision(ctx context.Context, tenant, runID string, now time.Time) (bool, *apperrors.Error)
}

func (r *MessagingRepository) WithinReplySettings(ctx context.Context, fn func(ReplySettingsStore) *apperrors.Error) *apperrors.Error {
	return r.Within(ctx, func(tx MessagingStore) *apperrors.Error { return fn(tx.(*MessagingRepository)) })
}

// ReplySettings reads the tenant's reply mode; a missing row is the unconfigured off default.
func (r *MessagingRepository) ReplySettings(ctx context.Context, tenant string, lock bool) (types.ReplySettings, *apperrors.Error) {
	var row replymodel.Settings
	q := r.db.WithContext(ctx).Where("tenant_id = ?", tenant)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := q.First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return types.ReplySettings{TenantID: tenant, Mode: types.ReplyModeOff}, nil
	}
	if err != nil {
		return types.ReplySettings{}, salesDBError(ctx, err)
	}
	value, mapErr := replymap.Settings(row)
	if mapErr != nil {
		return types.ReplySettings{}, apperrors.ErrSystemError(ctx, "stored reply settings are invalid")
	}
	return value, nil
}

func (r *MessagingRepository) SaveReplySettings(ctx context.Context, value types.ReplySettings, create bool) *apperrors.Error {
	row := replymap.SettingsRow(value)
	if create {
		result := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		if result.Error != nil {
			return salesDBError(ctx, result.Error)
		}
		if result.RowsAffected != 1 {
			return apperrors.ErrConflict(ctx, "reply settings", "changed; refresh before retrying")
		}
		return nil
	}
	result := r.db.WithContext(ctx).Model(&replymodel.Settings{}).Where("tenant_id = ? AND version = ?", value.TenantID, value.Version-1).
		Select("auto_send_answers", "auto_send_written_answers", "version", "updated_by", "updated_at").Updates(&row)
	if result.Error != nil {
		return salesDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrConflict(ctx, "reply settings", "changed; refresh before retrying")
	}
	return nil
}

func (r *MessagingRepository) SyncBotAgent(ctx context.Context, tenant string, state types.BotAgentState) *apperrors.Error {
	if err := newAgentSync(ctx, r.db).applyBotState(tenant, state); err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// SupersedeLiveProposals supersedes the turn's live (routing or pending) proposals and rejects their pending drafts.
func (r *MessagingRepository) SupersedeLiveProposals(ctx context.Context, tenant, turn string, now time.Time) *apperrors.Error {
	db := r.db.WithContext(ctx)
	if err := db.Model(&messagingmodel.Message{}).
		Where("tenant_id = ? AND draft_state = ? AND id IN (?)", tenant, types.DraftPending,
			db.Model(&replymodel.Proposal{}).Select("draft_message_id").
				Where("tenant_id = ? AND turn_id = ? AND status = ? AND draft_message_id IS NOT NULL", tenant, turn, types.ProposalPending)).
		Update("draft_state", types.DraftRejected).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if err := db.Model(&replymodel.Proposal{}).
		Where("tenant_id = ? AND turn_id = ? AND status IN ?", tenant, turn, []string{types.ProposalRouting, types.ProposalPending}).
		Updates(map[string]any{"status": types.ProposalSuperseded, "version": gorm.Expr("version + 1"), "updated_at": now}).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// InsertRouting supersedes the turn's live proposals and records a new decision record (status routing) for the bot
// send action, so a turn has at most one live proposal and it always answers the newest message.
func (r *MessagingRepository) InsertRouting(ctx context.Context, value types.ReplyProposal) *apperrors.Error {
	if err := r.SupersedeLiveProposals(ctx, value.TenantID, value.TurnID, value.CreatedAt); err != nil {
		return err
	}
	row := replymap.ProposalRow(value)
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

func (r *MessagingRepository) Proposal(ctx context.Context, tenant, id string, lock bool) (*types.ReplyProposal, *apperrors.Error) {
	var row replymodel.Proposal
	q := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&row).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := replymap.Proposal(row)
	return &value, nil
}

// SaveProposal updates the proposal only if it is still at value.Version-1. A proposal with a draft moves its pending
// draft along (P6): once the proposal is no longer pending the draft becomes approved (sent) or rejected, in the same
// write, so the draft state always mirrors the proposal.
func (r *MessagingRepository) SaveProposal(ctx context.Context, value types.ReplyProposal) *apperrors.Error {
	row := replymap.ProposalRow(value)
	db := r.db.WithContext(ctx)
	result := db.Model(&replymodel.Proposal{}).Where("tenant_id = ? AND id = ? AND version = ?", value.TenantID, value.ID, value.Version-1).
		Select("status", "route", "source", "script_version_id", "ai_run_id", "text", "reason", "decided_by", "sent_message_id", "edited", "cited_source_ids", "draft_message_id", "ai_input_tokens", "ai_output_tokens", "ai_cached_input_tokens", "version", "updated_at").
		Updates(&row)
	if result.Error != nil {
		return salesDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrConflict(ctx, "proposal", "changed; refresh before retrying")
	}
	if state := types.DraftStateFor(value.Status); value.DraftMessageID != "" && state != types.DraftPending {
		if err := db.Model(&messagingmodel.Message{}).Where("tenant_id = ? AND id = ? AND draft_state = ?", value.TenantID, value.DraftMessageID, types.DraftPending).
			Update("draft_state", state).Error; err != nil {
			return salesDBError(ctx, err)
		}
	}
	return nil
}

// ProposalByDraft reads the proposal a draft message belongs to; a draft of another tenant or without a proposal is
// not found.
func (r *MessagingRepository) ProposalByDraft(ctx context.Context, tenant, draft string, lock bool) (*types.ReplyProposal, *apperrors.Error) {
	var row replymodel.Proposal
	q := r.db.WithContext(ctx).Where("tenant_id = ? AND draft_message_id = ?", tenant, draft)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&row).Error; err != nil {
		if stderrors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperrors.ErrNotFound(ctx, "draft", "not found")
		}
		return nil, salesDBError(ctx, err)
	}
	value := replymap.Proposal(row)
	return &value, nil
}

// Message reads one message of the tenant.
func (r *MessagingRepository) Message(ctx context.Context, tenant, id string) (*types.MessagingMessage, *apperrors.Error) {
	var row messagingmodel.Message
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id).First(&row).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.Message(row)
	return &value, nil
}

// LatestInbound returns the newest customer message of a turn; nil when it has none.
func (r *MessagingRepository) LatestInbound(ctx context.Context, tenant, turn string) (*types.MessagingMessage, *apperrors.Error) {
	var row messagingmodel.Message
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND turn_id = ? AND direction = ? AND draft_state = ?", tenant, turn, "inbound", types.DraftNone).Order("id DESC").First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.Message(row)
	return &value, nil
}

// RecentMessages returns up to limit messages of a turn created before the given message, oldest first.
func (r *MessagingRepository) RecentMessages(ctx context.Context, tenant, turn, before string, limit int) ([]types.MessagingMessage, *apperrors.Error) {
	rows := []messagingmodel.Message{}
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND turn_id = ? AND id < ? AND draft_state = ?", tenant, turn, before, types.DraftNone).Order("id DESC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	result := make([]types.MessagingMessage, len(rows))
	for i, row := range rows {
		result[len(rows)-1-i] = persistencemap.Message(row)
	}
	return result, nil
}

// CancelPendingBotSends cancels the turn's automatic (bot-authored) sends that have not been dispatched: the intent
// is still pending and its outbox event was never handed to the relay. Such a send provably never reached the
// connector: its outbox event becomes cancelled (distinct from a relay give-up, which is failed) and its message
// failed/cancelled. A send whose event is already leased or published is dispatched and is left to be reconciled
// from the connector's outcome. Lock order: thread (held by the caller), outbound intents, outbox events; the
// caller saves the turn afterwards.
func (r *MessagingRepository) CancelPendingBotSends(ctx context.Context, tenant, turn string, now time.Time) (int, *apperrors.Error) {
	return r.cancelUndispatched(ctx, tenant, turn, true, now)
}

// CancelUndispatchedSends is CancelPendingBotSends for every author: a manual session close cancels staff and bot
// sends that never reached the connector. Dispatched sends are reconciled from the connector's outcome.
func (r *MessagingRepository) CancelUndispatchedSends(ctx context.Context, tenant, turn string, now time.Time) (int, *apperrors.Error) {
	return r.cancelUndispatched(ctx, tenant, turn, false, now)
}

func (r *MessagingRepository) cancelUndispatched(ctx context.Context, tenant, turn string, botOnly bool, now time.Time) (int, *apperrors.Error) {
	db := r.db.WithContext(ctx)
	var ids []string
	actor := ""
	if botOnly {
		actor = types.BotActorID
	}
	if err := db.Raw(`SELECT i.id FROM outbound_intents i JOIN messaging_messages m ON m.tenant_id = i.tenant_id AND m.id = i.message_id
WHERE i.tenant_id = ? AND m.turn_id = ? AND (CAST(? AS text) = '' OR m.actor_id = ?) AND i.status = ? ORDER BY i.id FOR UPDATE OF i`, tenant, turn, actor, actor, types.IntentPending).Scan(&ids).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	if len(ids) == 0 {
		return 0, nil
	}
	var undispatched []string
	if err := db.Raw(`UPDATE `+outbox.Conversation+` SET state = ? WHERE event_type = ? AND aggregate_id IN ? AND state = ? RETURNING aggregate_id`,
		model.DomainEventStateCancelled, model.DomainEventOutboundIntent, ids, model.DomainEventStatePending).Scan(&undispatched).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	if len(undispatched) == 0 {
		return 0, nil
	}
	if err := db.Model(&messagingmodel.OutboundAttempt{}).Where("tenant_id = ? AND intent_id IN ? AND status = ?", tenant, undispatched, types.IntentPending).
		Updates(map[string]any{"status": types.IntentCancelled, "completed_at": now}).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	if err := db.Model(&messagingmodel.OutboundIntent{}).Where("tenant_id = ? AND id IN ? AND status = ?", tenant, undispatched, types.IntentPending).
		Updates(map[string]any{"status": types.IntentCancelled, "error_category": types.DeliveryCancelledReason, "updated_at": now}).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	if err := db.Model(&messagingmodel.Message{}).
		Where("tenant_id = ? AND delivery_status = ? AND id IN (?)", tenant, types.DeliverySending,
			db.Model(&messagingmodel.OutboundIntent{}).Select("message_id").Where("tenant_id = ? AND id IN ?", tenant, undispatched)).
		Updates(map[string]any{"delivery_status": types.DeliveryFailed, "delivery_error_reason": types.DeliveryCancelledReason}).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	return len(undispatched), nil
}

// ScriptVersionActive reports whether the version is still its script's active version, share-locking the script
// row so a concurrent deactivate/archive (which locks it for update) waits until this transaction ends.
func (r *MessagingRepository) ScriptVersionActive(ctx context.Context, tenant, version string) (bool, *apperrors.Error) {
	var ids []string
	if err := r.db.WithContext(ctx).Raw(`SELECT id FROM scripts WHERE tenant_id = ? AND active_version_id = ? AND status = ? FOR SHARE`,
		tenant, version, types.ScriptStatusActive).Scan(&ids).Error; err != nil {
		return false, salesDBError(ctx, err)
	}
	return len(ids) == 1, nil
}

// ScriptVersionAnswer returns the answer of a script version that is its script's active version (ok false
// otherwise), locking the script row like ScriptVersionActive.
func (r *MessagingRepository) ScriptVersionAnswer(ctx context.Context, tenant, version string) (string, bool, *apperrors.Error) {
	var answers []string
	if err := r.db.WithContext(ctx).Raw(`SELECT v.answer FROM scripts s JOIN script_versions v ON v.tenant_id = s.tenant_id AND v.id = s.active_version_id
		WHERE s.tenant_id = ? AND s.active_version_id = ? AND s.status = ? FOR SHARE OF s`, tenant, version, types.ScriptStatusActive).Scan(&answers).Error; err != nil {
		return "", false, salesDBError(ctx, err)
	}
	if len(answers) != 1 {
		return "", false, nil
	}
	return answers[0], true, nil
}

// AIAnswerStats counts decided AI answers (source ai, route answer): staff-reviewed ones (sent with a recorded edit
// flag, or discarded by a person) decided since reviewedSince, and bot-sent ones decided since autoSince. A
// discarded stale proposal still counts as a rejection; sends from before the edit flag existed are not counted. The
// source/route/status values are literals so the partial index idx_messaging_reply_proposals_ai_answers also applies
// to generic prepared plans.
// AIAnswerStats returns one bot agent's readiness counts (all of the tenant's AI answers when agent is empty) with the
// tenant's automatic AI answers since autoSince (the per-tenant daily cap).
func (r *MessagingRepository) AIAnswerStats(ctx context.Context, tenant, agent string, reviewedSince, autoSince time.Time) (types.AIAnswerStats, *apperrors.Error) {
	var row struct{ Reviewed, Accepted, AutoSent int64 }
	if err := r.db.WithContext(ctx).Raw(`SELECT
  count(*) FILTER (WHERE updated_at >= ? AND (? = '' OR bot_agent_id::text = ?) AND ((status = 'sent' AND edited IS NOT NULL) OR status = 'discarded')) AS reviewed,
  count(*) FILTER (WHERE updated_at >= ? AND (? = '' OR bot_agent_id::text = ?) AND status = 'sent' AND edited = false) AS accepted,
  count(*) FILTER (WHERE updated_at >= ? AND status = 'auto_sent') AS auto_sent
FROM messaging_reply_proposals
WHERE tenant_id = ? AND source = 'ai' AND route = 'answer' AND status IN ('sent', 'auto_sent', 'discarded') AND updated_at >= ?`,
		reviewedSince, agent, agent, reviewedSince, agent, agent, autoSince, tenant, minTime(reviewedSince, autoSince)).Scan(&row).Error; err != nil {
		return types.AIAnswerStats{}, salesDBError(ctx, err)
	}
	return types.AIAnswerStats{Reviewed: row.Reviewed, Accepted: row.Accepted, AutoSent: row.AutoSent}, nil
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// LiveProposals returns the turn's live proposals (routing or pending, at most one) with their script label.
func (r *MessagingRepository) LiveProposals(ctx context.Context, tenant, turn string) ([]types.ProposalView, *apperrors.Error) {
	rows := []replymodel.ProposalLabel{}
	if err := r.db.WithContext(ctx).Table("messaging_reply_proposals AS p").
		Select("p.*, s.name AS script_name, v.number AS script_version").
		Joins("LEFT JOIN script_versions v ON v.tenant_id = p.tenant_id AND v.id = p.script_version_id").
		Joins("LEFT JOIN scripts s ON s.tenant_id = v.tenant_id AND s.id = v.script_id").
		Where("p.tenant_id = ? AND p.turn_id = ? AND p.status IN ?", tenant, turn, []string{types.ProposalRouting, types.ProposalPending}).
		Order("p.id DESC").Limit(5).Scan(&rows).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	result := make([]types.ProposalView, len(rows))
	for i, row := range rows {
		result[i] = replymap.ProposalView(row)
	}
	if len(result) == 0 || result[0].Proposal.Status != types.ProposalRouting {
		// The bot worker preparing an answer (P9b) shows as a routing proposal ahead of any pending one.
		waiting, err := r.WaitingBotDecision(ctx, tenant, turn)
		if err != nil {
			return nil, err
		}
		if waiting != nil {
			routing := types.ProposalView{Proposal: types.ReplyProposal{ID: waiting.ID, TenantID: tenant, ThreadID: waiting.ThreadID, TurnID: turn,
				TriggerMessageID: waiting.TriggerMessageID, ControlGeneration: waiting.ControlGeneration, ContextRevision: waiting.ContextRevision,
				Status: types.ProposalRouting, RequestedBy: waiting.RequestedBy, Version: 1, CreatedAt: waiting.CreatedAt, UpdatedAt: waiting.UpdatedAt}}
			result = append([]types.ProposalView{routing}, result...)
		}
	}
	if err := r.labelCitations(ctx, tenant, result); err != nil {
		return nil, err
	}
	return result, nil
}

// labelCitations resolves the current names of cited products, knowledge documents and scripts with one bounded,
// tenant-scoped query per kind. A source that no longer exists keeps an empty label.
func (r *MessagingRepository) labelCitations(ctx context.Context, tenant string, views []types.ProposalView) *apperrors.Error {
	ids := map[string][]string{}
	for _, view := range views {
		for _, cited := range view.Proposal.CitedSourceIDs {
			if kind, id, ok := citationTarget(cited); ok {
				ids[kind] = append(ids[kind], id)
			}
		}
	}
	queries := map[string]string{
		types.KnowledgeSourceProduct:  "SELECT id, name AS label FROM products WHERE tenant_id = ? AND id IN ?",
		types.KnowledgeSourceDocument: "SELECT id, title AS label FROM knowledge_documents WHERE tenant_id = ? AND id IN ? AND deleted_at IS NULL",
		types.KnowledgeSourceScript:   "SELECT id, name AS label FROM scripts WHERE tenant_id = ? AND id IN ?",
		types.CitationKindOrder:       "SELECT id, order_number AS label FROM orders WHERE tenant_id = ? AND id IN ? AND deleted_at IS NULL",
	}
	labels := map[string]string{}
	for kind, query := range queries {
		if len(ids[kind]) == 0 {
			continue
		}
		var rows []struct{ ID, Label string }
		if err := r.db.WithContext(ctx).Raw(query, tenant, ids[kind]).Scan(&rows).Error; err != nil {
			return salesDBError(ctx, err)
		}
		for _, row := range rows {
			labels[kind+":"+row.ID] = row.Label
		}
	}
	for i := range views {
		for _, cited := range views[i].Proposal.CitedSourceIDs {
			kind, id, _ := citationTarget(cited)
			views[i].Citations = append(views[i].Citations, types.ProposalCitation{SourceID: cited, Kind: kind, Label: labels[kind+":"+id]})
		}
	}
	return nil
}

// citationTarget is the record a cited source names: kind:id, or for a live tool record tool:kind:id the same kind
// and id (a tool product is the synced product).
func citationTarget(cited string) (kind, id string, ok bool) {
	kind, id, ok = strings.Cut(cited, ":")
	if kind == types.CitationKindTool {
		kind, id, ok = strings.Cut(id, ":")
	}
	return kind, id, ok
}

var (
	_ ReplySettingsStore = (*MessagingRepository)(nil)
	_ ReplyRouterStore   = (*MessagingRepository)(nil)
)

func (r *MessagingRepository) SetTurnCustomerIntent(ctx context.Context, tenant, thread, turn, intent string) *apperrors.Error {
	if types.ValidCustomerIntent(intent) == "" {
		return apperrors.ErrBadRequest(ctx).SetDetail("unknown customer intent")
	}
	r.markConversation(tenant, thread)
	if err := r.db.WithContext(ctx).Model(&messagingmodel.Turn{}).Where("tenant_id = ? AND id = ?", tenant, turn).
		Update("customer_intent", intent).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// playbookTestsGateSQL reads the published content hash and the hash that last passed the bot's tests.
const playbookTestsGateSQL = `SELECT v.content_hash AS published, p.tests_content_hash AS tested FROM bot_playbooks p
	JOIN bot_playbook_versions v ON v.tenant_id = p.tenant_id AND v.bot_id = p.bot_id AND v.id = p.active_version_id
	JOIN agents a ON a.tenant_id = p.tenant_id AND a.bot_id = p.bot_id
	WHERE p.tenant_id = ? AND a.id = ?`

func (r *MessagingRepository) PlaybookTestsGate(ctx context.Context, tenant, botAgent string) (bool, bool, *apperrors.Error) {
	var rows []struct {
		Published string
		Tested    *string
	}
	if err := r.db.WithContext(ctx).Raw(playbookTestsGateSQL, tenant, botAgent).Scan(&rows).Error; err != nil {
		return false, false, salesDBError(ctx, err)
	}
	if len(rows) == 0 {
		return false, false, nil
	}
	return true, rows[0].Tested != nil && *rows[0].Tested == rows[0].Published, nil
}

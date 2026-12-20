package repository

import (
	"context"
	"database/sql"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"gorm.io/gorm"
)

// MessagingQueryStore is the read side of messaging. Implementations must not write.
type MessagingQueryStore interface {
	ReadWithin(context.Context, func(MessagingQueryStore) *apperrors.Error) *apperrors.Error
	ReadScope(context.Context, string, string) (types.MessagingScope, *apperrors.Error)
	Conversations(context.Context, string, string, types.MessagingQuery) (types.MessagingPage, *apperrors.Error)
	Thread(context.Context, string, string, bool) (*types.MessagingThread, *apperrors.Error)
	CurrentTurn(context.Context, string, string) (*types.MessagingTurn, *apperrors.Error)
	LatestTurn(context.Context, string, string) (*types.MessagingTurn, *apperrors.Error)
	Summary(context.Context, string) (types.MessagingSummary, *apperrors.Error)
	Messages(context.Context, string, string, types.MessagingQuery) ([]types.MessagingMessage, string, *apperrors.Error)
	// LiveProposals returns the session's routing or pending bot reply proposals with their script source label.
	LiveProposals(context.Context, string, string) ([]types.ProposalView, *apperrors.Error)
	// Sessions lists a thread's sessions newest first with message statistics and linked orders.
	Sessions(context.Context, string, string, types.MessagingQuery) (types.MessagingSessionPage, *apperrors.Error)
	// Uploads returns the tenant's staff upload records for the given media ids (absent ids are omitted).
	Uploads(context.Context, string, []string) (map[string]types.MessagingUpload, *apperrors.Error)
	// ThreadRouting is the routing rule of the thread's own agent. See agent_routing.go.
	ThreadRouting(ctx context.Context, tenant, thread string) (types.AgentRouting, *apperrors.Error)
}

// ReadWithin runs fn in one read-only transaction so multi-query reads share a snapshot.
func (r *MessagingRepository) ReadWithin(ctx context.Context, fn func(MessagingQueryStore) *apperrors.Error) *apperrors.Error {
	var failure *apperrors.Error
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		failure = fn(NewMessagingRepository(tx))
		if failure != nil {
			return failure
		}
		return nil
	}, &sql.TxOptions{ReadOnly: true})
	if failure != nil {
		return failure
	}
	if err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// ReadScope resolves membership without row locks, which a read-only transaction cannot take.
func (r *MessagingRepository) ReadScope(ctx context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error) {
	var workspace model.Tenant
	if err := r.db.WithContext(ctx).Where("id = ?", tenant).First(&workspace).Error; err != nil {
		return types.MessagingScope{}, salesDBError(ctx, err)
	}
	var members int64
	if err := r.db.WithContext(ctx).Model(&model.TenantMember{}).Where("tenant_id = ? AND user_id = ?", tenant, actor).Count(&members).Error; err != nil {
		return types.MessagingScope{}, salesDBError(ctx, err)
	}
	return types.MessagingScope{Active: workspace.Status == model.TenantStatusActive, Member: members > 0, Owner: workspace.OwnerID == actor}, nil
}

// Conversations reads the conversation read model; it never touches the write-side thread and session tables. Every
// filter except all lists engaged threads only (waiting for a member, or with an open session); idle threads stay
// visible under all.
func (r *MessagingRepository) Conversations(ctx context.Context, tenant, actor string, input types.MessagingQuery) (types.MessagingPage, *apperrors.Error) {
	rows := []messagingmodel.ConversationView{}
	q := r.db.WithContext(ctx).Where("tenant_id = ?", tenant)
	if input.AgentID != "" {
		q = q.Where("agent_id = ?", input.AgentID)
	}
	switch input.Filter {
	case types.FilterWaiting:
		// The thread waits for a member of its agent's team.
		q = q.Where("state = ?", types.ThreadWaiting)
	case types.FilterReview:
		// A bot answer waits for staff review (review_pending is only ever set on an open bot session).
		q = q.Where("state = ? AND review_pending", types.ThreadBot)
	case types.FilterBot:
		q = q.Where("state = ?", types.ThreadBot)
	case types.FilterMine:
		// The caller handles the open session.
		q = q.Where("state = ? AND handler_member_id = ?", types.ThreadMember, actor)
	}
	if input.Sort == "priority" {
		return r.conversationsByPriority(ctx, q, actor, input)
	}
	if input.Cursor != "" {
		q = q.Where("thread_id < ?", input.Cursor)
	}
	if err := q.Order("thread_id DESC").Limit(input.Limit + 1).Find(&rows).Error; err != nil {
		return types.MessagingPage{}, salesDBError(ctx, err)
	}
	result := types.MessagingPage{Items: []types.MessagingConversation{}}
	if len(rows) > input.Limit {
		rows = rows[:input.Limit]
		result.NextCursor = rows[len(rows)-1].ThreadID
	}
	for _, row := range rows {
		thread, turn := persistencemap.ConversationView(row)
		result.Items = append(result.Items, types.MessagingConversation{Thread: thread, Turn: turn})
	}
	return result, nil
}

// conversationRank is the SQL of the sort=priority rank (types.ConversationRank*), from the thread state; the single
// placeholder is the actor.
const conversationRank = `CASE
  WHEN state = 'bot' AND review_pending THEN 0
  WHEN state = 'waiting' THEN 1
  WHEN state = 'member' AND handler_member_id = ? THEN 2
  WHEN state = 'bot' THEN 3
  WHEN state = 'member' THEN 4
  ELSE 5 END`

// conversationsByPriority pages the filtered conversations by rank, then newest first, with a rank_thread keyset.
func (r *MessagingRepository) conversationsByPriority(ctx context.Context, q *gorm.DB, actor string, input types.MessagingQuery) (types.MessagingPage, *apperrors.Error) {
	rows := []struct {
		messagingmodel.ConversationView
		Rank int
	}{}
	q = q.Select("*, ("+conversationRank+") AS rank", actor)
	if rank, thread, ok := types.ParseRankCursor(input.Cursor); ok {
		q = q.Where("(("+conversationRank+") > ? OR (("+conversationRank+") = ? AND thread_id < ?))", actor, rank, actor, rank, thread)
	}
	if err := q.Model(&messagingmodel.ConversationView{}).Order("rank, thread_id DESC").Limit(input.Limit + 1).Find(&rows).Error; err != nil {
		return types.MessagingPage{}, salesDBError(ctx, err)
	}
	result := types.MessagingPage{Items: []types.MessagingConversation{}}
	if len(rows) > input.Limit {
		rows = rows[:input.Limit]
		last := rows[len(rows)-1]
		result.NextCursor = types.RankCursor(last.Rank, last.ThreadID)
	}
	for _, row := range rows {
		thread, turn := persistencemap.ConversationView(row.ConversationView)
		result.Items = append(result.Items, types.MessagingConversation{Thread: thread, Turn: turn})
	}
	return result, nil
}

// Summary counts, from the read model, the tenant's conversations that need a person: threads waiting for a member of
// their agent's team, and bot sessions whose draft waits for staff review.
func (r *MessagingRepository) Summary(ctx context.Context, tenant string) (types.MessagingSummary, *apperrors.Error) {
	var row struct{ Waiting, Review int64 }
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FILTER (WHERE state = 'waiting') AS waiting,
		count(*) FILTER (WHERE state = 'bot' AND review_pending) AS review
		FROM messaging_conversation_views WHERE tenant_id = ? AND (state = 'waiting' OR review_pending)`, tenant).Scan(&row).Error; err != nil {
		return types.MessagingSummary{}, salesDBError(ctx, err)
	}
	return types.MessagingSummary{WaitingStaff: row.Waiting, ReviewPending: row.Review}, nil
}

// Messages pages a thread's conversation history newest first by message number (thread_seq, EPIC-013 R1). The
// cursor stays the ID of the last message returned; the next page holds the messages numbered below it, and a cursor
// that names no message of this thread yields an empty page.
func (r *MessagingRepository) Messages(ctx context.Context, tenant, thread string, input types.MessagingQuery) ([]types.MessagingMessage, string, *apperrors.Error) {
	rows := []messagingmodel.Message{}
	// Drafts (P6) are reviewed separately and are not conversation history; they have no number.
	q := r.db.WithContext(ctx).Where("tenant_id = ? AND thread_id = ? AND thread_seq IS NOT NULL", tenant, thread)
	if input.Cursor != "" {
		q = q.Where("thread_seq < (SELECT c.thread_seq FROM messaging_messages c WHERE c.tenant_id = ? AND c.thread_id = ? AND c.id = ?)", tenant, thread, input.Cursor)
	}
	if err := q.Order("thread_seq DESC").Limit(input.Limit + 1).Find(&rows).Error; err != nil {
		return nil, "", salesDBError(ctx, err)
	}
	next := ""
	if len(rows) > input.Limit {
		rows = rows[:input.Limit]
		next = rows[len(rows)-1].ID
	}
	result := make([]types.MessagingMessage, len(rows))
	for i, row := range rows {
		result[i] = persistencemap.Message(row)
	}
	if err := r.loadAttachments(ctx, tenant, result); err != nil {
		return nil, "", err
	}
	return result, next, nil
}

// loadAttachments fills the stored attachments of the media messages in one query.
func (r *MessagingRepository) loadAttachments(ctx context.Context, tenant string, messages []types.MessagingMessage) *apperrors.Error {
	ids := []string{}
	index := map[string]int{}
	for i, message := range messages {
		if message.ContentType == types.ContentMedia {
			ids = append(ids, message.ID)
			index[message.ID] = i
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows := []messagingmodel.Attachment{}
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND message_id IN ?", tenant, ids).Order("message_id, position").Find(&rows).Error; err != nil {
		return salesDBError(ctx, err)
	}
	grouped := map[string][]messagingmodel.Attachment{}
	for _, row := range rows {
		grouped[row.MessageID] = append(grouped[row.MessageID], row)
	}
	for id, group := range grouped {
		messages[index[id]].Attachments = persistencemap.Attachments(group)
	}
	return nil
}

package repository

import (
	"context"
	stderrors "errors"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	channelmap "github.com/TruongHoang2004/Hexta/services/api/internal/mapper/channel/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

// MessagingStore is the persistence of the conversation commands. Every method runs on the caller's transaction
// (Within); the messaging command process is the only one that opens write transactions on conversation tables.
type MessagingStore interface {
	Within(context.Context, func(MessagingStore) *apperrors.Error) *apperrors.Error
	Scope(context.Context, string, string) (types.MessagingScope, *apperrors.Error)
	MemberExists(context.Context, string, string) (bool, *apperrors.Error)
	// Threads. See messaging_threads.go: a thread is keyed by its customer (external_key) and its agent.
	Thread(context.Context, string, string, bool) (*types.MessagingThread, *apperrors.Error)
	CustomerThreads(ctx context.Context, tenant, externalKey string) ([]types.MessagingThread, *apperrors.Error)
	InsertThread(context.Context, types.MessagingThread) *apperrors.Error
	ConnectionAgentID(ctx context.Context, tenant, connection string) (string, *apperrors.Error)
	SaveThread(context.Context, types.MessagingThread) *apperrors.Error
	RenameThread(context.Context, string, string, string) *apperrors.Error
	SetThreadAvatar(context.Context, string, string, string) *apperrors.Error
	// Sessions and the thread state. See messaging_sessions.go: one opening helper, one closing write, one waiting
	// write; each moves the thread's state and version with the session change.
	CurrentTurn(context.Context, string, string) (*types.MessagingTurn, *apperrors.Error)
	LatestTurn(context.Context, string, string) (*types.MessagingTurn, *apperrors.Error)
	Turn(context.Context, string, string) (*types.MessagingTurn, *apperrors.Error)
	OpenSession(ctx context.Context, thread *types.MessagingThread, handlerKind, member string, at time.Time) (*types.MessagingTurn, *apperrors.Error)
	SaveTurn(context.Context, types.MessagingTurn) *apperrors.Error
	CloseTurn(ctx context.Context, thread *types.MessagingThread, turn *types.MessagingTurn, closure types.TurnClosure, now time.Time) (bool, *apperrors.Error)
	SetThreadWaiting(ctx context.Context, thread *types.MessagingThread, reason string, now time.Time) *apperrors.Error
	SaveSessionOutcome(context.Context, types.MessagingTurn) *apperrors.Error
	// SetTurnCustomerIntent labels the session with the customer's intent (one of types.CustomerIntents) without
	// changing its version: a label never conflicts with an action.
	SetTurnCustomerIntent(ctx context.Context, tenant, thread, turn, intent string) *apperrors.Error
	// Messages belong to the thread; a conversation message (not a draft) gets the thread's next number, which
	// InsertMessage writes back into the message.
	MessageByKey(context.Context, string, string) (*types.MessagingMessage, *apperrors.Error)
	InsertMessage(context.Context, *types.MessagingMessage) *apperrors.Error
	Message(context.Context, string, string) (*types.MessagingMessage, *apperrors.Error)
	// Reads and writes by session range. See messaging_ranges.go.
	LatestInbound(ctx context.Context, tenant, thread string, fromSeq int64) (*types.MessagingMessage, *apperrors.Error)
	RecentMessages(ctx context.Context, tenant, thread string, beforeSeq int64, limit int) ([]types.MessagingMessage, *apperrors.Error)
	SessionReplied(context.Context, types.MessagingTurn) (bool, *apperrors.Error)
	CancelUndispatchedSends(context.Context, types.MessagingTurn, time.Time) (int, *apperrors.Error)
	Audit(context.Context, string, string, string, string, string, any) *apperrors.Error
	InsertUpload(context.Context, types.MessagingUpload) *apperrors.Error
	Uploads(context.Context, string, []string) (map[string]types.MessagingUpload, *apperrors.Error)
	SendConnection(context.Context, string, string) (*types.ChannelConnection, *apperrors.Error)
	InsertOutbound(context.Context, types.OutboundIntent, types.OutboundAttempt, *model.DomainEvent) *apperrors.Error
	// Routing. See agent_routing.go: a thread's rule is its own agent's (thread.agent_id).
	ThreadRouting(ctx context.Context, tenant, thread string) (types.AgentRouting, *apperrors.Error)
	AgentRouting(ctx context.Context, tenant, agent string) (types.AgentRouting, *apperrors.Error)
	// TeamMember reports whether the user is a member of the team and a current member of the tenant (E8).
	TeamMember(ctx context.Context, tenant, team, member string) (bool, *apperrors.Error)
	// Bot reply proposals (MVP 5). See reply_repository.go.
	InsertRouting(context.Context, types.ReplyProposal) *apperrors.Error
	SupersedeLiveProposals(ctx context.Context, tenant, turn string, now time.Time) *apperrors.Error
	// Bot worker decisions (P9b: ask-bot records a request, bot send checks it). See bot_runtime_repository.go.
	InsertBotDecision(ctx context.Context, value types.BotDecision) (bool, *apperrors.Error)
	BotDecision(ctx context.Context, tenant, id string) (*types.BotDecision, *apperrors.Error)
	WaitingBotDecision(ctx context.Context, tenant, turn string) (*types.BotDecision, *apperrors.Error)
	Proposal(context.Context, string, string, bool) (*types.ReplyProposal, *apperrors.Error)
	ProposalByDraft(context.Context, string, string, bool) (*types.ReplyProposal, *apperrors.Error)
	SaveProposal(context.Context, types.ReplyProposal) *apperrors.Error
	ScriptVersionActive(context.Context, string, string) (bool, *apperrors.Error)
	ScriptVersionAnswer(ctx context.Context, tenant, version string) (string, bool, *apperrors.Error)
	AIAnswerStats(context.Context, string, string, time.Time, time.Time) (types.AIAnswerStats, *apperrors.Error)
	// Staff review examples (owner decision 2026-12-04). See review_example_repository.go and bot_tool_repository.go.
	InsertReviewExample(context.Context, types.ReviewExample) (bool, *apperrors.Error)
	ThreadOrders(ctx context.Context, tenant, thread string, limit int) ([]model.Order, *apperrors.Error)
	EnqueueKnowledgeSync(ctx context.Context, tenant, sourceType, sourceID string, at time.Time) *apperrors.Error
}
type MessagingRepository struct {
	*SalesRepository
	// dirty collects threads changed in this transaction; nil outside transactions, where nothing is tracked.
	dirty map[conversationKey]struct{}
	// agentEvents queues this transaction's agent events in order (see agent_events.go).
	agentEvents []agent.AgentEvent
}

func NewMessagingRepository(db *gorm.DB) *MessagingRepository {
	return &MessagingRepository{SalesRepository: NewSalesRepository(db)}
}

// newTxMessagingRepository tracks changed threads so the transaction can emit conversation events before commit.
func newTxMessagingRepository(tx *gorm.DB) *MessagingRepository {
	repo := NewMessagingRepository(tx)
	repo.dirty = map[conversationKey]struct{}{}
	return repo
}
func (r *MessagingRepository) Within(ctx context.Context, fn func(MessagingStore) *apperrors.Error) *apperrors.Error {
	var failure *apperrors.Error
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		repo := newTxMessagingRepository(tx)
		if failure = fn(repo); failure == nil {
			failure = repo.flushEvents(ctx)
		}
		if failure != nil {
			return failure
		}
		return nil
	})
	if failure != nil {
		return failure
	}
	if err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}
func (r *MessagingRepository) MemberExists(ctx context.Context, tenant, actor string) (bool, *apperrors.Error) {
	member, err := r.Member(ctx, tenant, actor)
	return member != nil, err
}
func (r *MessagingRepository) Thread(ctx context.Context, tenant, id string, lock bool) (*types.MessagingThread, *apperrors.Error) {
	var row messagingmodel.Thread
	q := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := q.First(&row).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.Thread(row)
	return &value, nil
}
func (r *MessagingRepository) SaveThread(ctx context.Context, value types.MessagingThread) *apperrors.Error {
	r.markConversation(value.TenantID, value.ID)
	if err := r.db.WithContext(ctx).Model(&messagingmodel.Thread{}).Where("tenant_id = ? AND id = ?", value.TenantID, value.ID).Update("updated_at", value.UpdatedAt).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}
func (r *MessagingRepository) MessageByKey(ctx context.Context, tenant, key string) (*types.MessagingMessage, *apperrors.Error) {
	var row messagingmodel.Message
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND request_key = ?", tenant, key).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.Message(row)
	return &value, nil
}

// threadLastSeq locks the thread row (every writer already holds it; taking it again is a no-op) and reads the last
// message number given out, so a session range is read in the same order as the numbers are given.
func (r *MessagingRepository) threadLastSeq(ctx context.Context, tenant, thread string) (int64, *apperrors.Error) {
	var row messagingmodel.Thread
	if err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Select("last_seq").
		Where("tenant_id = ? AND id = ?", tenant, thread).First(&row).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	return row.LastSeq, nil
}

// nextThreadSeq gives out the thread's next message number with one UPDATE … RETURNING in the caller's transaction:
// the row lock orders the numbers of concurrent writers, so they are dense and follow commit order (design 4.4).
func (r *MessagingRepository) nextThreadSeq(ctx context.Context, tenant, thread string) (int64, *apperrors.Error) {
	var seq []int64
	if err := r.db.WithContext(ctx).Raw(`UPDATE messaging_threads SET last_seq = last_seq + 1 WHERE tenant_id = ? AND id = ? RETURNING last_seq`,
		tenant, thread).Scan(&seq).Error; err != nil {
		return 0, salesDBError(ctx, err)
	}
	if len(seq) != 1 {
		return 0, apperrors.ErrNotFound(ctx, "conversation", "not found")
	}
	return seq[0], nil
}

// InsertMessage stores a message of a thread and, for a media message, its attachment rows in the same transaction. A
// conversation message takes the thread's next number (thread_seq); a draft takes none (E7). A message carries no
// session (D10): the session whose range holds its number covers it. A bot-written message names the thread's agent as
// its author; a member's message names nobody (actor_id is the member).
func (r *MessagingRepository) InsertMessage(ctx context.Context, value *types.MessagingMessage) *apperrors.Error {
	value.ThreadSeq = 0
	if value.Status != types.MessageStatusDraft {
		seq, err := r.nextThreadSeq(ctx, value.TenantID, value.ThreadID)
		if err != nil {
			return err
		}
		value.ThreadSeq = seq
	}
	row := persistencemap.MessageRow(*value)
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if attachments := persistencemap.AttachmentRows(*value); len(attachments) > 0 {
		if err := r.db.WithContext(ctx).Create(&attachments).Error; err != nil {
			return salesDBError(ctx, err)
		}
	}
	if value.Direction == "outbound" && value.ActorID == types.BotActorID {
		var authors []string
		if err := r.db.WithContext(ctx).Raw(`UPDATE messaging_messages m SET author_agent_id = th.agent_id FROM messaging_threads th
			WHERE m.tenant_id = ? AND m.id = ? AND th.tenant_id = m.tenant_id AND th.id = m.thread_id RETURNING m.author_agent_id::text`,
			value.TenantID, value.ID).Scan(&authors).Error; err != nil {
			return salesDBError(ctx, err)
		}
		if len(authors) == 1 {
			value.AuthorAgentID = authors[0]
		}
	}
	if value.Status == types.MessageStatusDraft {
		// A draft is not a conversation message; it has no agent event.
		return nil
	}
	return r.messageWritten(ctx, *value)
}

// InsertUpload records a staff upload; recording the same media id again is a no-op (idempotent upload requests).
func (r *MessagingRepository) InsertUpload(ctx context.Context, value types.MessagingUpload) *apperrors.Error {
	row := persistencemap.UploadRow(value)
	if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// Uploads reads the tenant's upload records by media id.
func (r *MessagingRepository) Uploads(ctx context.Context, tenant string, ids []string) (map[string]types.MessagingUpload, *apperrors.Error) {
	result := map[string]types.MessagingUpload{}
	if len(ids) == 0 {
		return result, nil
	}
	rows := []messagingmodel.Upload{}
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND media_id IN ?", tenant, ids).Find(&rows).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	for _, row := range rows {
		result[row.MediaID] = persistencemap.Upload(row)
	}
	return result, nil
}

// SetThreadAvatar replaces a thread's avatar object. The change is marked so this transaction emits
// messaging.conversation.changed and the Desk read model follows.
func (r *MessagingRepository) SetThreadAvatar(ctx context.Context, tenant, thread, mediaID string) *apperrors.Error {
	r.markConversation(tenant, thread)
	if err := r.db.WithContext(ctx).Model(&messagingmodel.Thread{}).Where("tenant_id = ? AND id = ?", tenant, thread).
		Update("avatar_media_id", mediaID).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// RenameThread replaces a thread's display name (a customer renamed themselves on the channel). The change is
// marked so this transaction emits messaging.conversation.changed and the Desk read model follows.
func (r *MessagingRepository) RenameThread(ctx context.Context, tenant, thread, name string) *apperrors.Error {
	r.markConversation(tenant, thread)
	if err := r.db.WithContext(ctx).Model(&messagingmodel.Thread{}).Where("tenant_id = ? AND id = ?", tenant, thread).
		Update("display_name", name).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// SendConnection share-locks the binding so a concurrent pause/disconnect serializes with intent creation.
func (r *MessagingRepository) SendConnection(ctx context.Context, tenant, id string) (*types.ChannelConnection, *apperrors.Error) {
	var row messagingmodel.Connection
	if err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "SHARE"}).Where("tenant_id = ? AND id = ?", tenant, id).First(&row).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := channelmap.Connection(row)
	return &value, nil
}

// InsertOutbound commits the intent, its single attempt and the outbox event with the outbound message.
func (r *MessagingRepository) InsertOutbound(ctx context.Context, intent types.OutboundIntent, attempt types.OutboundAttempt, event *model.DomainEvent) *apperrors.Error {
	intentRow := channelmap.IntentRow(intent)
	attemptRow := channelmap.AttemptRow(attempt)
	db := r.db.WithContext(ctx)
	for _, row := range []any{&intentRow, &attemptRow} {
		if err := db.Create(row).Error; err != nil {
			return salesDBError(ctx, err)
		}
	}
	if err := db.Table(event.OutboxTable()).Create(event).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

func (r *MessagingRepository) Scope(ctx context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error) {
	workspace, err := r.Tenant(ctx, tenant)
	if err != nil {
		return types.MessagingScope{}, err
	}
	member, err := r.Member(ctx, tenant, actor)
	if err != nil {
		return types.MessagingScope{}, err
	}
	return types.MessagingScope{Active: workspace.Status == model.TenantStatusActive, Member: member != nil, Owner: workspace.OwnerID == actor}, nil
}

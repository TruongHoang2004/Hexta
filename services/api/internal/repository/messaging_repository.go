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
	"maps"
	"time"
)

type MessagingStore interface {
	Within(context.Context, func(MessagingStore) *apperrors.Error) *apperrors.Error
	Scope(context.Context, string, string) (types.MessagingScope, *apperrors.Error)
	MemberExists(context.Context, string, string) (bool, *apperrors.Error)
	Thread(context.Context, string, string, bool) (*types.MessagingThread, *apperrors.Error)
	UpsertThread(context.Context, types.MessagingThread) (*types.MessagingThread, *apperrors.Error)
	CurrentTurn(context.Context, string, string) (*types.MessagingTurn, *apperrors.Error)
	LatestTurn(context.Context, string, string) (*types.MessagingTurn, *apperrors.Error)
	Turn(context.Context, string, string) (*types.MessagingTurn, *apperrors.Error)
	SaveTurn(context.Context, types.MessagingTurn, bool) *apperrors.Error
	SaveThread(context.Context, types.MessagingThread) *apperrors.Error
	MessageByKey(context.Context, string, string) (*types.MessagingMessage, *apperrors.Error)
	// InsertMessage stores the message; a conversation message (not a draft) gets the thread's next number, which is
	// written back into the message.
	InsertMessage(context.Context, *types.MessagingMessage) *apperrors.Error
	Audit(context.Context, string, string, string, string, string, any) *apperrors.Error
	BindThreadChannel(context.Context, string, string, string, string) *apperrors.Error
	RenameThread(context.Context, string, string, string) *apperrors.Error
	SetThreadAvatar(context.Context, string, string, string) *apperrors.Error
	InsertUpload(context.Context, types.MessagingUpload) *apperrors.Error
	Uploads(context.Context, string, []string) (map[string]types.MessagingUpload, *apperrors.Error)
	SendConnection(context.Context, string, string) (*types.ChannelConnection, *apperrors.Error)
	InsertOutbound(context.Context, types.OutboundIntent, types.OutboundAttempt, *model.DomainEvent) *apperrors.Error
	// Bot reply routing and proposals (MVP 5). See reply_repository.go.
	ReplySettings(context.Context, string, bool) (types.ReplySettings, *apperrors.Error)
	// ThreadRouting is the routing rule of the thread's inbox (agent conversation P4). See inbox_routing.go.
	ThreadRouting(ctx context.Context, tenant, thread string) (types.InboxRouting, *apperrors.Error)
	InsertRouting(context.Context, types.ReplyProposal) *apperrors.Error
	SupersedeLiveProposals(ctx context.Context, tenant, turn string, now time.Time) *apperrors.Error
	// Bot worker decisions (P9b: ask-bot records a request, bot send checks it). See bot_runtime_repository.go.
	InsertBotDecision(ctx context.Context, value types.BotDecision) (bool, *apperrors.Error)
	BotDecision(ctx context.Context, tenant, id string) (*types.BotDecision, *apperrors.Error)
	WaitingBotDecision(ctx context.Context, tenant, turn string) (*types.BotDecision, *apperrors.Error)
	Proposal(context.Context, string, string, bool) (*types.ReplyProposal, *apperrors.Error)
	ProposalByDraft(context.Context, string, string, bool) (*types.ReplyProposal, *apperrors.Error)
	SaveProposal(context.Context, types.ReplyProposal) *apperrors.Error
	Message(context.Context, string, string) (*types.MessagingMessage, *apperrors.Error)
	LatestInbound(context.Context, string, string) (*types.MessagingMessage, *apperrors.Error)
	RecentMessages(context.Context, string, string, string, int) ([]types.MessagingMessage, *apperrors.Error)
	CancelPendingBotSends(context.Context, string, string, time.Time) (int, *apperrors.Error)
	// Conversation sessions. See messaging_session_repository.go and messaging_turn_expiry.go.
	CloseTurn(context.Context, types.MessagingTurn, types.TurnClosure, time.Time) (bool, *apperrors.Error)
	CancelUndispatchedSends(context.Context, string, string, time.Time) (int, *apperrors.Error)
	SaveSessionOutcome(context.Context, types.MessagingTurn) *apperrors.Error
	ScriptVersionActive(context.Context, string, string) (bool, *apperrors.Error)
	ScriptVersionAnswer(ctx context.Context, tenant, version string) (string, bool, *apperrors.Error)
	// SetTurnCustomerIntent labels the turn with the customer's intent (one of types.CustomerIntents) without
	// changing its version: a label never conflicts with an action.
	SetTurnCustomerIntent(ctx context.Context, tenant, thread, turn, intent string) *apperrors.Error
	AIAnswerStats(context.Context, string, string, time.Time, time.Time) (types.AIAnswerStats, *apperrors.Error)
	// Agent action lookups (agent conversation P5). See messaging_agents.go.
	Agent(ctx context.Context, tenant, id string) (*types.Agent, *apperrors.Error)
	MemberAgent(ctx context.Context, tenant, member string) (*types.Agent, *apperrors.Error)
	DefaultTeamID(ctx context.Context, tenant string) (string, *apperrors.Error)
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
func (r *MessagingRepository) UpsertThread(ctx context.Context, value types.MessagingThread) (*types.MessagingThread, *apperrors.Error) {
	row := persistencemap.ThreadRow(value)
	if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "tenant_id"}, {Name: "external_key"}}, DoNothing: true}).Create(&row).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	row = messagingmodel.Thread{}
	if err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND external_key = ?", value.TenantID, value.ExternalKey).First(&row).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	value = persistencemap.Thread(row)
	r.markConversation(value.TenantID, value.ID)
	return &value, nil
}
func (r *MessagingRepository) CurrentTurn(ctx context.Context, tenant, thread string) (*types.MessagingTurn, *apperrors.Error) {
	var row messagingmodel.Turn
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND thread_id = ? AND lifecycle = 'open'", tenant, thread).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.Turn(row)
	return &value, nil
}

// LatestTurn returns the open turn, or else the most recently opened closed turn; nil when the thread has none.
// Turn IDs are UUIDv7, so ID order is creation order.
func (r *MessagingRepository) LatestTurn(ctx context.Context, tenant, thread string) (*types.MessagingTurn, *apperrors.Error) {
	var row messagingmodel.Turn
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND thread_id = ?", tenant, thread).Order("lifecycle = 'open' DESC, id DESC").First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.Turn(row)
	return &value, nil
}
func (r *MessagingRepository) Turn(ctx context.Context, tenant, id string) (*types.MessagingTurn, *apperrors.Error) {
	var row messagingmodel.Turn
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id).First(&row).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	value := persistencemap.Turn(row)
	return &value, nil
}

// SaveTurn creates a turn or writes the next version of one. A new turn's range starts after the thread's last message
// number (first_seq = last_seq + 1, EPIC-013 R1); opened_at is value.OpenedAt, else its last activity. The range is
// never changed by an update: only CloseTurn sets last_seq.
func (r *MessagingRepository) SaveTurn(ctx context.Context, value types.MessagingTurn, create bool) *apperrors.Error {
	r.markConversation(value.TenantID, value.ThreadID)
	row := persistencemap.TurnRow(value)
	// The assignment (legacy and agent-model fields) is written only through turnAssignmentColumns.
	columns := turnAssignmentColumns(value)
	if create {
		last, err := r.threadLastSeq(ctx, value.TenantID, value.ThreadID)
		if err != nil {
			return err
		}
		opened := row.OpenedAt
		if opened.IsZero() {
			opened = row.LastActivityAt
		}
		maps.Copy(columns, map[string]any{"id": row.ID, "tenant_id": row.TenantID, "thread_id": row.ThreadID, "lifecycle": row.Lifecycle,
			"context_revision": row.ContextRevision, "control_generation": row.ControlGeneration, "version": row.Version, "last_activity_at": row.LastActivityAt,
			"closed_at": row.ClosedAt, "review_pending": row.ReviewPending, "close_cause": row.CloseCause, "closed_by": row.ClosedBy, "outcome": row.Outcome,
			"note": row.Note, "last_handler_id": row.LastHandlerID, "first_seq": last + 1, "opened_at": opened})
		if err := r.db.WithContext(ctx).Model(&messagingmodel.Turn{}).Create(columns).Error; err != nil {
			return salesDBError(ctx, err)
		}
		return r.turnWritten(ctx, nil, value)
	}
	before, err := r.turnAgentState(ctx, value.TenantID, value.ID, value.Version-1)
	if err != nil {
		return err
	}
	// last_activity_at only moves forward: the delivery consumer advances it without the thread lock or a version
	// bump (RecordSendActivity), so a writer holding an earlier read must not write the older value back.
	maps.Copy(columns, map[string]any{"review_pending": row.ReviewPending, "lifecycle": row.Lifecycle, "context_revision": row.ContextRevision,
		"control_generation": row.ControlGeneration, "version": row.Version,
		"last_activity_at": gorm.Expr("GREATEST(last_activity_at, ?)", row.LastActivityAt), "closed_at": row.ClosedAt,
		// Any assignment records the session's handler; unassignment and return-to-bot keep the last one.
		"last_handler_id": gorm.Expr("COALESCE(CAST(? AS varchar), last_handler_id)", row.AssigneeID)})
	result := r.db.WithContext(ctx).Model(&messagingmodel.Turn{}).Where("tenant_id = ? AND id = ? AND version = ?", value.TenantID, value.ID, value.Version-1).
		Updates(columns)
	if result.Error != nil {
		return salesDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrConflict(ctx, "turn", "changed; refresh before retrying")
	}
	return r.turnWritten(ctx, before, value)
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

// messageAuthorSQL resolves the author agent of an outbound message from its actor (P6), with the mapping of the draft
// backfill migration: the bot actor -> the tenant's default bot agent, a member -> that member's human agent, else
// NULL. Arguments: actor, bot actor, tenant, tenant, actor.
const messageAuthorSQL = `COALESCE(CASE WHEN ? = ? THEN ` + defaultBotAgentSQL + ` END, ` + memberAgentSQL + `)`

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

// InsertMessage stores a message and, for a media message, its attachment rows in the same transaction. A
// conversation message takes the thread's next number (thread_seq); a draft takes none (E7).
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
	if value.Direction == "outbound" {
		if err := r.db.WithContext(ctx).Exec(`UPDATE messaging_messages SET author_agent_id = `+messageAuthorSQL+` WHERE tenant_id = ? AND id = ?`,
			value.ActorID, types.BotActorID, value.TenantID, value.TenantID, value.ActorID, value.TenantID, value.ID).Error; err != nil {
			return salesDBError(ctx, err)
		}
	}
	if value.Status == types.MessageStatusDraft {
		// A draft is not a conversation message yet; agent events for drafts are not part of the P7 contract.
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

// BindThreadChannel records the provider recipient once; an existing binding is never reassigned.
func (r *MessagingRepository) BindThreadChannel(ctx context.Context, tenant, thread, connection, recipient string) *apperrors.Error {
	r.markConversation(tenant, thread)
	if err := r.db.WithContext(ctx).Model(&messagingmodel.Thread{}).Where("tenant_id = ? AND id = ? AND connection_id IS NULL", tenant, thread).
		Updates(map[string]any{"connection_id": connection, "recipient_id": recipient}).Error; err != nil {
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

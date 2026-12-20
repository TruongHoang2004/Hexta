package repository

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

// MaintenanceTx is the conversation-table cascade of a settings change (a channel pause or disconnect, a change of a
// connection's agent). The public API never runs it: it asks the messaging command process, the only writer of conversation
// tables, after its own settings transaction commits.
type MaintenanceTx interface {
	RealignTurns(ctx context.Context, tenant, connection string) (int, *apperrors.Error)
	CancelPendingIntents(ctx context.Context, tenant, connection, reason string, now time.Time) *apperrors.Error
}

// MaintenanceStore runs a cascade in one transaction that also emits the conversation and agent events it causes.
type MaintenanceStore interface {
	WithinMaintenance(context.Context, func(MaintenanceTx) *apperrors.Error) *apperrors.Error
}

func (r *MessagingRepository) WithinMaintenance(ctx context.Context, fn func(MaintenanceTx) *apperrors.Error) *apperrors.Error {
	return r.Within(ctx, func(tx MessagingStore) *apperrors.Error { return fn(tx.(*MessagingRepository)) })
}

// CancelPendingIntents cancels undelivered intents and marks their messages failed with the given reason.
func (r *MessagingRepository) CancelPendingIntents(ctx context.Context, tenant, connection, reason string, now time.Time) *apperrors.Error {
	db := r.db.WithContext(ctx)
	if err := db.Exec(`UPDATE messaging_messages m SET delivery_status=?, delivery_error_reason=? FROM outbound_intents i
		WHERE i.tenant_id=? AND i.connection_id=? AND i.status=? AND m.tenant_id=i.tenant_id AND m.id=i.message_id`, types.DeliveryFailed, reason, tenant, connection, types.IntentPending).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if err := db.Exec(`UPDATE outbound_attempts a SET status=?, completed_at=? FROM outbound_intents i
		WHERE i.tenant_id=? AND i.connection_id=? AND i.status=? AND a.tenant_id=i.tenant_id AND a.intent_id=i.id AND a.status=?`, types.IntentCancelled, now, tenant, connection, types.IntentPending, types.IntentPending).Error; err != nil {
		return salesDBError(ctx, err)
	}
	if err := db.Exec(`UPDATE outbound_intents SET status=?, error_category=?, updated_at=? WHERE tenant_id=? AND connection_id=? AND status=?`, types.IntentCancelled, reason, now, tenant, connection, types.IntentPending).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

var _ MaintenanceStore = (*MessagingRepository)(nil)

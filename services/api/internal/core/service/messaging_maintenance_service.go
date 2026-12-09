package service

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// TurnMaintenance is the conversation-table cascade of a settings change. The messaging command process, the only
// writer of conversation tables, implements it (TurnMaintenanceService); the public API reaches it over the write
// boundary gRPC client and calls it after its own settings transaction commits. Both operations are idempotent:
// each recomputes from current state, so a repeated call is a no-op.
type TurnMaintenance interface {
	// RealignTurns recomputes the inbox and bot of the turns of one inbox (inbox not empty) or of one connection's
	// threads (connection not empty) and returns how many turns changed.
	RealignTurns(ctx context.Context, tenant, inbox, connection string) (int, *apperrors.Error)
	// CancelPendingIntents fails the undelivered sends of a paused or disconnected connection with the given reason.
	CancelPendingIntents(ctx context.Context, tenant, connection, reason string) *apperrors.Error
}

// TurnMaintenanceService runs the cascades in the messaging command process.
type TurnMaintenanceService struct {
	store repository.MaintenanceStore
	now   func() time.Time
}

func NewTurnMaintenanceService(store repository.MaintenanceStore) *TurnMaintenanceService {
	return &TurnMaintenanceService{store: store, now: func() time.Time { return time.Now().UTC() }}
}

func (s *TurnMaintenanceService) RealignTurns(ctx context.Context, tenant, inbox, connection string) (int, *apperrors.Error) {
	if (inbox == "") == (connection == "") {
		return 0, apperrors.ErrBadRequest(ctx).SetDetail("exactly one of inbox and connection required")
	}
	realigned := 0
	err := s.store.WithinMaintenance(ctx, func(tx repository.MaintenanceTx) *apperrors.Error {
		var err *apperrors.Error
		realigned, err = tx.RealignTurns(ctx, tenant, inbox, connection)
		return err
	})
	return realigned, err
}

func (s *TurnMaintenanceService) CancelPendingIntents(ctx context.Context, tenant, connection, reason string) *apperrors.Error {
	return s.store.WithinMaintenance(ctx, func(tx repository.MaintenanceTx) *apperrors.Error {
		return tx.CancelPendingIntents(ctx, tenant, connection, reason, s.now())
	})
}

var _ TurnMaintenance = (*TurnMaintenanceService)(nil)

// realignRequest is one deferred RealignTurns call.
type realignRequest struct{ inbox, connection string }

// deferredRealign wraps a settings transaction's store so a RealignTurns call is recorded, not executed: the public
// API holds no write access to turns. The recorded requests run through TurnMaintenance after the transaction
// commits. The count is unknown inside the transaction, so the recorded call reports 0.
type deferredRealign struct {
	repository.ReplySettingsStore
	out *[]realignRequest
}

func (d *deferredRealign) RealignTurns(_ context.Context, _, inbox, connection string) (int, *apperrors.Error) {
	for _, existing := range *d.out {
		if existing == (realignRequest{inbox, connection}) {
			return 0, nil
		}
	}
	*d.out = append(*d.out, realignRequest{inbox, connection})
	return 0, nil
}

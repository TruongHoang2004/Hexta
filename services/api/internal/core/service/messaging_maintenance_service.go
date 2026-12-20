package service

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// TurnMaintenance is the conversation-table cascade of a settings change. The messaging command process, the only
// writer of conversation tables, implements it (TurnMaintenanceService); the public API reaches it over the write
// boundary gRPC client and calls it after its own settings transaction commits. It is idempotent: it recomputes from
// current state, so a repeated call is a no-op. Agent and team settings need no cascade: a thread reads its routing
// rule through its own agent, and a change of a connection's agent never touches an existing thread.
type TurnMaintenance interface {
	// CancelPendingIntents fails the undelivered sends of a paused or disconnected connection with the given reason.
	CancelPendingIntents(ctx context.Context, tenant, connection, reason string) *apperrors.Error
}

// TurnMaintenanceService runs the cascade in the messaging command process.
type TurnMaintenanceService struct {
	store repository.MaintenanceStore
	now   func() time.Time
}

func NewTurnMaintenanceService(store repository.MaintenanceStore) *TurnMaintenanceService {
	return &TurnMaintenanceService{store: store, now: func() time.Time { return time.Now().UTC() }}
}

func (s *TurnMaintenanceService) CancelPendingIntents(ctx context.Context, tenant, connection, reason string) *apperrors.Error {
	return s.store.WithinMaintenance(ctx, func(tx repository.MaintenanceTx) *apperrors.Error {
		return tx.CancelPendingIntents(ctx, tenant, connection, reason, s.now())
	})
}

var _ TurnMaintenance = (*TurnMaintenanceService)(nil)

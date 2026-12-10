package repository

import (
	"context"
	"encoding/json"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/connections"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func connectionChangedEvent(row messagingmodel.Connection) connections.ConnectionChanged {
	event := connections.ConnectionChanged{TenantID: row.TenantID, ConnectionID: row.ID, Platform: row.Platform, AccountID: row.AccountID,
		AccountName: row.AccountName, AccountUsername: row.AccountUsername, Enabled: row.Enabled, Status: row.Status, Version: row.Version}
	if row.ChannelID != nil {
		event.ChannelID = *row.ChannelID
	}
	if row.LastErrorCode != nil {
		event.LastErrorCode = *row.LastErrorCode
	}
	if row.LastErrorMessage != nil {
		event.LastErrorMessage = *row.LastErrorMessage
	}
	return event
}

func writeConnectionEvent(db *gorm.DB, row messagingmodel.Connection) error {
	payload, err := json.Marshal(connectionChangedEvent(row))
	if err != nil {
		return err
	}
	event := model.DomainEvent{ID: uuid.NewString(), TenantID: row.TenantID, EventType: connections.ConnectionChangedEventType, AggregateID: row.ID,
		Payload: string(payload), State: model.DomainEventStatePending}
	return db.Table(event.OutboxTable()).Create(&event).Error
}

// emitConnectionChanged queues a connection.changed event for one connection in the caller's transaction, so the
// change and its event commit together. A connection that does not exist emits nothing.
func (r *ChannelRepository) emitConnectionChanged(ctx context.Context, tenant, id string) error {
	var rows []messagingmodel.Connection
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenant, id).Find(&rows).Error; err != nil || len(rows) == 0 {
		return err
	}
	return writeConnectionEvent(r.db.WithContext(ctx), rows[0])
}

// EmitAllConnectionEvents queues one connection.changed event per existing connection (or per connection of one
// tenant when tenant is set): the backfill that seeds the conversation context's projection. Snapshots keep their
// version, so running it again is harmless. It returns the number of events queued.
func (r *ChannelRepository) EmitAllConnectionEvents(ctx context.Context, tenant string) (int, *apperrors.Error) {
	var rows []messagingmodel.Connection
	query := r.db.WithContext(ctx).Order("tenant_id, id")
	if tenant != "" {
		query = query.Where("tenant_id = ?", tenant)
	}
	if err := query.Find(&rows).Error; err != nil {
		return 0, channelDBError(ctx, err)
	}
	for _, row := range rows {
		if err := writeConnectionEvent(r.db.WithContext(ctx), row); err != nil {
			return 0, channelDBError(ctx, err)
		}
	}
	return len(rows), nil
}

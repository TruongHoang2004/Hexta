package repository

import (
	"context"
	"encoding/json"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/channels"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/google/uuid"
)

type channelSnapshot struct {
	ID              string
	TenantID        string
	Platform        string
	AccountID       string
	AccountName     string
	AccountUsername string
	GrantedScopes   string
	UpdatedAt       time.Time
	Active          bool
	Connection      string
}

const channelSnapshotSQL = `SELECT c.id, c.tenant_id, c.platform, c.account_id, c.account_name, c.account_username, c.granted_scopes, c.updated_at,
	COALESCE((SELECT m.status FROM messaging_connections m WHERE m.tenant_id = c.tenant_id AND m.channel_id = c.id AND m.status <> 'disconnected'
		ORDER BY m.updated_at DESC, m.id LIMIT 1), '') AS connection,
	EXISTS (SELECT 1 FROM messaging_connections m WHERE m.tenant_id = c.tenant_id AND m.channel_id = c.id AND m.status <> 'disconnected') AS active
	FROM channels c`

// channelChangedEvent is the full current state of a channel. Version is the channel's last update in microseconds,
// which only grows per channel, so consumers can ignore replays and reordering (see channels.ChannelChanged).
func channelChangedEvent(s channelSnapshot) channels.ChannelChanged {
	return channels.ChannelChanged{TenantID: s.TenantID, ChannelID: s.ID, Platform: s.Platform, AccountID: s.AccountID, AccountName: s.AccountName,
		AccountUsername: s.AccountUsername, GrantedScopes: s.GrantedScopes, Active: s.Active, ConnectionStatus: s.Connection, Version: s.UpdatedAt.UnixMicro()}
}

func (r *ChannelRepository) writeChannelEvent(ctx context.Context, s channelSnapshot) error {
	payload, err := json.Marshal(channelChangedEvent(s))
	if err != nil {
		return err
	}
	event := model.DomainEvent{ID: uuid.NewString(), TenantID: s.TenantID, EventType: channels.ChannelChangedEventType, AggregateID: s.ID,
		Payload: string(payload), State: model.DomainEventStatePending}
	return r.db.WithContext(ctx).Table(event.OutboxTable()).Create(&event).Error
}

// emitChannelChanged queues a channel.changed event for one channel in the caller's transaction, so the registry
// change and its event commit together. A channel that does not exist emits nothing.
func (r *ChannelRepository) emitChannelChanged(ctx context.Context, tenant, channel string) error {
	var rows []channelSnapshot
	if err := r.db.WithContext(ctx).Raw(channelSnapshotSQL+` WHERE c.tenant_id = ? AND c.id = ?`, tenant, channel).Scan(&rows).Error; err != nil || len(rows) == 0 {
		return err
	}
	return r.writeChannelEvent(ctx, rows[0])
}

// EmitAllChannelEvents queues one channel.changed event per existing channel (or per channel of one tenant when
// tenant is set): the backfill that seeds the publishing service's channel read model before it goes live. Events are
// snapshots keyed by an unchanged version, so running it again is harmless. It returns the number of events queued.
func (r *ChannelRepository) EmitAllChannelEvents(ctx context.Context, tenant string) (int, *apperrors.Error) {
	query, args := channelSnapshotSQL+` ORDER BY c.tenant_id, c.id`, []any{}
	if tenant != "" {
		query, args = channelSnapshotSQL+` WHERE c.tenant_id = ? ORDER BY c.id`, []any{tenant}
	}
	var rows []channelSnapshot
	if err := r.db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return 0, channelDBError(ctx, err)
	}
	for _, row := range rows {
		if err := r.writeChannelEvent(ctx, row); err != nil {
			return 0, channelDBError(ctx, err)
		}
	}
	return len(rows), nil
}

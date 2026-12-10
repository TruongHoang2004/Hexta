package repository

import (
	"context"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/channels"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"gorm.io/gorm"
)

// PublishingChannelRef is the publishing service's local copy of one channel of the core registry.
type PublishingChannelRef struct {
	TenantID         string
	ChannelID        string
	Platform         string
	AccountID        string
	AccountName      string
	AccountUsername  string
	GrantedScopes    string
	Active           bool
	ConnectionStatus string
	SourceVersion    int64
}

// PublishingChannelRefRepository maintains publishing_channel_refs in hexta_publishing from channel.changed events.
type PublishingChannelRefRepository struct{ db *gorm.DB }

func NewPublishingChannelRefRepository(db *gorm.DB) *PublishingChannelRefRepository {
	return &PublishingChannelRefRepository{db: db}
}

// Apply upserts one channel snapshot and reports whether it changed the row. A snapshot whose version is not newer
// than the stored one is ignored, so replays and reordered events cannot roll a channel back.
func (r *PublishingChannelRefRepository) Apply(ctx context.Context, event channels.ChannelChanged) (bool, *apperrors.Error) {
	if err := event.Validate(); err != nil {
		return false, apperrors.ErrBadRequest(ctx).SetDetail("invalid channel event")
	}
	result := r.db.WithContext(ctx).Exec(`INSERT INTO publishing_channel_refs
		(tenant_id, channel_id, platform, account_id, account_name, account_username, granted_scopes, active, connection_status, source_version, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, clock_timestamp())
		ON CONFLICT (tenant_id, channel_id) DO UPDATE SET platform = excluded.platform, account_id = excluded.account_id,
			account_name = excluded.account_name, account_username = excluded.account_username, granted_scopes = excluded.granted_scopes,
			active = excluded.active, connection_status = excluded.connection_status, source_version = excluded.source_version, updated_at = clock_timestamp()
		WHERE publishing_channel_refs.source_version < excluded.source_version`,
		event.TenantID, event.ChannelID, event.Platform, event.AccountID, event.AccountName, event.AccountUsername, event.GrantedScopes, event.Active, event.ConnectionStatus, event.Version)
	if result.Error != nil {
		return false, apperrors.ErrSystemError(ctx, "channel reference persistence failed")
	}
	return result.RowsAffected == 1, nil
}

// Get returns one channel reference, or nil when the channel is unknown.
func (r *PublishingChannelRefRepository) Get(ctx context.Context, tenant, channel string) (*PublishingChannelRef, *apperrors.Error) {
	var rows []PublishingChannelRef
	if err := r.db.WithContext(ctx).Raw(`SELECT tenant_id, channel_id, platform, account_id, account_name, account_username, granted_scopes, active, connection_status, source_version
		FROM publishing_channel_refs WHERE tenant_id = ? AND channel_id = ?`, tenant, channel).Scan(&rows).Error; err != nil {
		return nil, apperrors.ErrSystemError(ctx, "channel reference lookup failed")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], nil
}

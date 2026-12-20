package repository

import (
	"context"
	"errors"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/connections"
	"gorm.io/gorm"
)

// Connections keeps messaging_connections as a projection of the connection lifecycle owned elsewhere (the connector
// is the target owner): inbox routing and outbound sends only need to know that a connection exists and is usable.
type Connections struct{ db *gorm.DB }

func NewConnections(db *gorm.DB) *Connections { return &Connections{db} }

// Apply upserts one connection snapshot and reports whether it changed the row. A snapshot whose version is not newer
// than the stored one is ignored, so replays and reordered events cannot roll a connection back.
func (s *Connections) Apply(ctx context.Context, event connections.ConnectionChanged) (bool, error) {
	if err := event.Validate(); err != nil {
		return false, errors.New("invalid connection event")
	}
	result := s.db.WithContext(ctx).Exec(`INSERT INTO messaging_connections
		(id, tenant_id, version, platform, account_id, enabled, account_name, account_username, status, last_error_code, last_error_message, updated_at, channel_id)
		VALUES (?::uuid, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), clock_timestamp(), NULLIF(?, '')::uuid)
		ON CONFLICT (id) DO UPDATE SET version = excluded.version, platform = excluded.platform, account_id = excluded.account_id,
			enabled = excluded.enabled, account_name = excluded.account_name, account_username = excluded.account_username,
			status = excluded.status, last_error_code = excluded.last_error_code, last_error_message = excluded.last_error_message,
			updated_at = clock_timestamp(), channel_id = excluded.channel_id
		WHERE messaging_connections.tenant_id = excluded.tenant_id AND messaging_connections.version < excluded.version`,
		event.ConnectionID, event.TenantID, event.Version, event.Platform, event.AccountID, event.Enabled, event.AccountName, event.AccountUsername,
		event.Status, event.LastErrorCode, event.LastErrorMessage, event.ChannelID)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

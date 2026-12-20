// Package connections holds channel connection events: the lifecycle of a tenant's link to a provider account.
package connections

import "errors"

// ConnectionChangedTopic carries ConnectionChanged inside events.Envelope. Producer: the owner of connections (the
// API's channel service today, the connector once it owns the lifecycle). Consumer: the conversation context, which
// keeps messaging_connections as a projection of it.
const ConnectionChangedTopic = "hexta.connections.events.v1"

// ConnectionChangedEventType is the envelope event_type and the outbox row type.
const ConnectionChangedEventType = "connection.changed"

// Connection statuses.
const (
	StatusActive       = "active"
	StatusPaused       = "paused"
	StatusDisconnected = "disconnected"
	StatusAuthExpired  = "auth_expired"
)

// ConnectionChanged is the full current state of one connection, emitted when it is connected, paused, resumed,
// renamed, reports an error or is disconnected. It is a snapshot, so a consumer applies it by upsert and a lost event
// heals with the next one; Version only grows per connection and a consumer ignores an event that is not newer than the
// one it stored. It carries no credentials: those stay with the connector.
type ConnectionChanged struct {
	TenantID     string `json:"tenant_id"`
	ConnectionID string `json:"connection_id"`
	// ChannelID is the channel registry entry behind the connection (empty for rows older than channels).
	ChannelID       string `json:"channel_id,omitempty"`
	Platform        string `json:"platform"`
	AccountID       string `json:"account_id"`
	AccountName     string `json:"account_name"`
	AccountUsername string `json:"account_username,omitempty"`
	Enabled         bool   `json:"enabled"`
	Status          string `json:"status"`
	// LastErrorCode and LastErrorMessage describe the last sync failure, for staff; they never carry secrets.
	LastErrorCode    string `json:"last_error_code,omitempty"`
	LastErrorMessage string `json:"last_error_message,omitempty"`
	Version          int64  `json:"version"`
}

// Key orders events per connection.
func (e ConnectionChanged) Key() string { return e.TenantID + ":" + e.ConnectionID }

func (e ConnectionChanged) Validate() error {
	if e.TenantID == "" || e.ConnectionID == "" || e.Platform == "" || e.AccountID == "" || e.Version < 1 {
		return errors.New("invalid connection change")
	}
	switch e.Status {
	case StatusActive, StatusPaused, StatusDisconnected, StatusAuthExpired:
		return nil
	}
	return errors.New("unknown connection status")
}

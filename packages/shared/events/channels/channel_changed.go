// Package channels holds channel registry events published by core-platform.
package channels

import "errors"

// ChannelChangedTopic carries ChannelChanged inside events.Envelope. Producer: API channel registry (outbox, not wired
// yet). Consumer: none yet; it is the channel registry feed for bounded contexts that keep their own channel copy.
const ChannelChangedTopic = "hexta.channels.events.v1"

// ChannelChangedEventType is the envelope event_type and the API outbox row type.
const ChannelChangedEventType = "channel.changed"

// ChannelChanged is the full current state of one channel, emitted whenever it is connected, renamed, re-authorized
// or disconnected. It is a snapshot, not a delta, so a consumer applies it by upsert and a lost event heals with the
// next one. Version only grows per channel; a consumer ignores an event whose Version is not newer than the stored one.
// It carries no tokens or credentials: those stay in the connector.
type ChannelChanged struct {
	TenantID        string `json:"tenant_id"`
	ChannelID       string `json:"channel_id"`
	Platform        string `json:"platform"`
	AccountID       string `json:"account_id"`
	AccountName     string `json:"account_name"`
	AccountUsername string `json:"account_username"`
	// GrantedScopes lists the provider permissions of the current authorization, comma separated; empty when unknown.
	GrantedScopes string `json:"granted_scopes"`
	// Active is false once the channel is disconnected; the consumer keeps the row so history stays resolvable.
	Active bool `json:"active"`
	// ConnectionStatus is the status of the channel's current connection (active, paused, auth_expired, ...), empty
	// when disconnected, so a consumer can tell an expired authorization from a healthy channel.
	ConnectionStatus string `json:"connection_status"`
	Version          int64  `json:"version"`
}

// Key orders events per channel.
func (e ChannelChanged) Key() string { return e.TenantID + ":" + e.ChannelID }

func (e ChannelChanged) Validate() error {
	if e.TenantID == "" || e.ChannelID == "" || e.Platform == "" || e.AccountID == "" || e.Version < 1 {
		return errors.New("invalid channel change")
	}
	return nil
}

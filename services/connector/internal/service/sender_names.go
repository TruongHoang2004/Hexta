package service

import (
	"context"
	"sync"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

// Sender name lookup defaults: one lookup never delays publication by more than SenderNameTimeout, a found name is
// reused for hours, and a failed or empty lookup is not retried for every message of the same customer.
const (
	SenderNameTimeout    = 3 * time.Second
	SenderNameTTL        = 6 * time.Hour
	SenderNameFailureTTL = 10 * time.Minute
	SenderNameMaxEntries = 10000
)

// CredentialStore reads a connection's sealed provider credential (outside any transaction).
type CredentialStore interface {
	ConnectionCredential(ctx context.Context, id string) (Connection, *Sealed, error)
}

type senderKey struct{ account, sender string }
type senderEntry struct {
	name    string
	expires time.Time
}

// SenderNames resolves the display name of a Facebook customer for an inbound event that lacks one.
//
// Placement: Facebook webhooks carry only the PSID, so the name needs a Graph call with the Page token. The call is
// made here, in the outbox relay just before Kafka publication, not in the webhook path: Store.Accept must stay free
// of network I/O and the webhook must answer Meta quickly, while the relay already runs outside any transaction and
// retries independently. The outbox row keeps the original payload; only the published copy carries the name.
//
// Every failure (missing/unreadable credential, Graph error, timeout) yields "" and the event is published without a
// name; the API then keeps the platform name. Results, including failures, are cached in memory per (Page, PSID) in
// a bounded map. Names and tokens are never logged.
type SenderNames struct {
	Store  CredentialStore
	Sealer Sealer
	Lookup plugin.ProfileLookup
	// Zero values use the package defaults.
	Timeout, TTL, FailureTTL time.Duration
	MaxEntries               int
	Now                      func() time.Time

	mu    sync.Mutex
	cache map[senderKey]senderEntry
}

func (s *SenderNames) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func orDefault[T int | time.Duration](v, d T) T {
	if v > 0 {
		return v
	}
	return d
}

// Enrich returns e with SenderName filled when it is a Facebook inbound message without one and a name is found.
func (s *SenderNames) Enrich(ctx context.Context, e messaging.MessageReceived) messaging.MessageReceived {
	if s == nil || e.SenderName != "" || e.Platform != events.PlatformFacebook || e.Direction != messaging.DirectionInbound || e.Sender == "" || e.Sender == e.AccountID {
		return e
	}
	key := senderKey{e.AccountID, e.Sender}
	if name, ok := s.cached(key); ok {
		e.SenderName = name
		return e
	}
	call, cancel := context.WithTimeout(ctx, orDefault(s.Timeout, SenderNameTimeout))
	defer cancel()
	name, ok := s.lookup(call, e)
	ttl := orDefault(s.TTL, SenderNameTTL)
	if !ok || name == "" {
		ttl = orDefault(s.FailureTTL, SenderNameFailureTTL)
	}
	// A cancelled parent (shutdown) is not the provider's fault; do not remember it as a failure.
	if ctx.Err() == nil {
		s.remember(key, name, ttl)
	}
	e.SenderName = name
	return e
}

func (s *SenderNames) lookup(ctx context.Context, e messaging.MessageReceived) (string, bool) {
	c, sealed, err := s.Store.ConnectionCredential(ctx, e.ConnectionID)
	if err != nil || sealed == nil || c.Platform != e.Platform || c.AccountID != e.AccountID {
		return "", false
	}
	token, err := s.Sealer.Open(sealed.Ciphertext, sealed.KeyVersion, connectionAD(c.ID))
	if err != nil {
		return "", false
	}
	name, err := s.Lookup.SenderName(ctx, string(token), e.Sender)
	if err != nil {
		return "", false
	}
	// Defensive: the contract must hold even if a lookup returns an unsanitized value.
	return messaging.SanitizeSenderName(name), true
}

func (s *SenderNames) cached(key senderKey) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.cache[key]
	if !ok {
		return "", false
	}
	if !s.now().Before(entry.expires) {
		delete(s.cache, key)
		return "", false
	}
	return entry.name, true
}

func (s *SenderNames) remember(key senderKey, name string, ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil {
		s.cache = map[senderKey]senderEntry{}
	}
	now := s.now()
	if _, exists := s.cache[key]; !exists && len(s.cache) >= orDefault(s.MaxEntries, SenderNameMaxEntries) {
		for k, v := range s.cache {
			if !now.Before(v.expires) {
				delete(s.cache, k)
			}
		}
		// Still full: drop arbitrary entries; a miss only costs one more bounded lookup.
		for k := range s.cache {
			if len(s.cache) < orDefault(s.MaxEntries, SenderNameMaxEntries) {
				break
			}
			delete(s.cache, k)
		}
	}
	s.cache[key] = senderEntry{name: name, expires: now.Add(ttl)}
}

package service

import (
	"context"
	"errors"
	"expvar"
	"strconv"
	"sync"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

// Sender name lookup defaults. The inbound relay is one serial loop shared by every tenant, so a lookup is short
// (SenderNameTimeout) and a breaker stops lookups while Graph is slow or failing. A found name is reused for hours;
// a definitive miss is not retried for every message of the same customer.
const (
	SenderNameTimeout          = 1500 * time.Millisecond
	SenderNameTTL              = 6 * time.Hour
	SenderNameFailureTTL       = 10 * time.Minute
	SenderNameMaxEntries       = 10000
	SenderNameBreakerThreshold = 5
	SenderNameBreakerCooldown  = 2 * time.Minute
)

// Failure categories counted in SenderNames.Failures. They never contain a PSID, name or token.
const (
	NameFailureCredential  = "credential"
	NameFailureTimeout     = "timeout"
	NameFailureBreakerOpen = "breaker_open"
	// Graph failures are "graph_<HTTP status>" for an error response, else "graph_<network|read|decode|error>".
)

// CredentialStore reads a connection's sealed provider credential (outside any transaction).
type CredentialStore interface {
	ConnectionCredential(ctx context.Context, id string) (Connection, *Sealed, error)
}

type senderKey struct{ account, sender string }
type senderEntry struct {
	profile plugin.Profile
	expires time.Time
}

// SenderNames resolves the display name (and profile picture URL) of a Facebook customer for a live inbound event
// that lacks one.
//
// Placement: Facebook webhooks carry only the PSID, so the name needs a Graph call with the Page token. The call is
// made here, in the outbox relay just before Kafka publication, not in the webhook path: Store.Accept must stay free
// of network I/O and the webhook must answer Meta quickly, while the relay already runs outside any transaction and
// retries independently. The outbox row keeps the original payload; only the published copy carries the name.
//
// Every failure (missing/unreadable credential, Graph error, timeout, open breaker) yields "" and the event is
// published without a name; the API then keeps the platform name. Results, including definitive misses, are cached
// in memory per (Page, PSID) in a bounded map, with the picture URL next to the name. Names, picture URLs and
// tokens are never logged.
//
// Breaker: the relay is serial across tenants, so a slow Graph would delay everyone by up to Timeout per uncached
// sender. After BreakerThreshold consecutive slow or unavailable lookups (timeout, network, HTTP 429 or 5xx) all
// lookups are skipped for BreakerCooldown; then one lookup is tried again. The breaker is global, not per Page: a
// Graph outage affects every Page at once, and a per-Page breaker would still let each Page stall the shared relay
// Threshold times. Fast definitive failures (missing credential, 4xx) do not trip it: they cost no delay and are
// cached per sender, and one Page's revoked token must not disable names for every other Page.
type SenderNames struct {
	Store  CredentialStore
	Sealer Sealer
	Lookup plugin.ProfileLookup
	// Zero values use the package defaults.
	Timeout, TTL, FailureTTL, BreakerCooldown time.Duration
	MaxEntries, BreakerThreshold              int
	Now                                       func() time.Time
	// Failures counts failed or skipped lookups by category; bootstrap publishes it through expvar.
	Failures expvar.Map

	mu        sync.Mutex
	cache     map[senderKey]senderEntry
	failures  int
	openUntil time.Time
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

// Enrich returns e with SenderName filled when it is a live Facebook inbound message without one and a name is found.
func (s *SenderNames) Enrich(ctx context.Context, e messaging.MessageReceived) messaging.MessageReceived {
	e, _ = s.EnrichProfile(ctx, e)
	return e
}

// EnrichProfile is Enrich that also returns the sender's profile picture URL (Facebook profile_pic, read in the same
// Graph call and cached with the name), or "" when none is known. The URL is customer data: never log it.
func (s *SenderNames) EnrichProfile(ctx context.Context, e messaging.MessageReceived) (messaging.MessageReceived, string) {
	// History and reconciliation never create or rename an inbox thread, so they need no name.
	if s == nil || e.SenderName != "" || e.Platform != events.PlatformFacebook || e.Direction != messaging.DirectionInbound || e.Purpose != "live" || e.Sender == "" || e.Sender == e.AccountID {
		return e, ""
	}
	key := senderKey{e.AccountID, e.Sender}
	if profile, ok := s.cached(key); ok {
		e.SenderName = profile.Name
		return e, profile.PictureURL
	}
	if s.breakerOpen() {
		// Not cached: the sender gets a real lookup once Graph recovers.
		s.Failures.Add(NameFailureBreakerOpen, 1)
		return e, ""
	}
	call, cancel := context.WithTimeout(ctx, orDefault(s.Timeout, SenderNameTimeout))
	defer cancel()
	profile, failure, slow := s.lookup(call, e)
	// A cancelled parent (shutdown) is not the provider's fault; neither count nor cache it.
	if ctx.Err() != nil {
		return e, ""
	}
	// A credential failure never reached Graph: it says nothing about Graph's health, so it neither counts toward the
	// breaker nor resets it (otherwise one Page with a broken credential could keep the breaker closed).
	if failure != NameFailureCredential {
		s.record(slow)
	}
	ttl := orDefault(s.TTL, SenderNameTTL)
	if failure != "" {
		s.Failures.Add(failure, 1)
	}
	if failure != "" || profile.Name == "" {
		ttl = orDefault(s.FailureTTL, SenderNameFailureTTL)
	}
	// A slow failure is not cached per sender: the breaker bounds the cost, and the name is fetched once it closes.
	if !slow {
		s.remember(key, profile, ttl)
	}
	e.SenderName = profile.Name
	return e, profile.PictureURL
}

// lookup returns the sanitized profile, or a failure category and whether the failure means Graph is
// slow/unavailable.
func (s *SenderNames) lookup(ctx context.Context, e messaging.MessageReceived) (profile plugin.Profile, failure string, slow bool) {
	c, sealed, err := s.Store.ConnectionCredential(ctx, e.ConnectionID)
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		// The credential read itself used up the lookup budget: count it as slow so the breaker bounds it.
		return plugin.Profile{}, NameFailureTimeout, true
	}
	if err != nil || sealed == nil || c.Platform != e.Platform || c.AccountID != e.AccountID {
		return plugin.Profile{}, NameFailureCredential, false
	}
	token, err := s.Sealer.Open(sealed.Ciphertext, sealed.KeyVersion, connectionAD(c.ID))
	if err != nil {
		return plugin.Profile{}, NameFailureCredential, false
	}
	profile, err = s.Lookup.SenderProfile(ctx, string(token), e.Sender)
	if err != nil {
		failure, slow = classifyNameFailure(ctx, err)
		return plugin.Profile{}, failure, slow
	}
	// Defensive: the contract must hold even if a lookup returns an unsanitized value.
	profile.Name = messaging.SanitizeSenderName(profile.Name)
	return profile, "", false
}

func classifyNameFailure(ctx context.Context, err error) (string, bool) {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return NameFailureTimeout, true
	}
	var pe *plugin.ProviderError
	if !errors.As(err, &pe) {
		return "graph_error", true
	}
	if pe.Status > 0 {
		return "graph_" + strconv.Itoa(pe.Status), pe.Status == 429 || pe.Status >= 500
	}
	switch pe.Code {
	case "network", "read":
		return "graph_" + pe.Code, true
	case "decode":
		return "graph_decode", false
	}
	return "graph_error", true
}

func (s *SenderNames) breakerOpen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now().Before(s.openUntil)
}

// record updates the breaker: a slow failure counts toward opening it, any other outcome means Graph answered.
func (s *SenderNames) record(slow bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slow {
		s.failures = 0
		return
	}
	s.failures++
	// After the cooldown one trial lookup runs; if it also fails the breaker reopens at once.
	if s.failures >= orDefault(s.BreakerThreshold, SenderNameBreakerThreshold) {
		s.openUntil = s.now().Add(orDefault(s.BreakerCooldown, SenderNameBreakerCooldown))
	}
}

func (s *SenderNames) cached(key senderKey) (plugin.Profile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.cache[key]
	if !ok {
		return plugin.Profile{}, false
	}
	if !s.now().Before(entry.expires) {
		delete(s.cache, key)
		return plugin.Profile{}, false
	}
	return entry.profile, true
}

func (s *SenderNames) remember(key senderKey, profile plugin.Profile, ttl time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil {
		s.cache = map[senderKey]senderEntry{}
	}
	now := s.now()
	limit := orDefault(s.MaxEntries, SenderNameMaxEntries)
	if _, exists := s.cache[key]; !exists && len(s.cache) >= limit {
		for k, v := range s.cache {
			if !now.Before(v.expires) {
				delete(s.cache, k)
			}
		}
		// Still full: drop arbitrary entries; a miss only costs one more bounded lookup.
		for k := range s.cache {
			if len(s.cache) < limit {
				break
			}
			delete(s.cache, k)
		}
	}
	s.cache[key] = senderEntry{profile: profile, expires: now.Add(ttl)}
}

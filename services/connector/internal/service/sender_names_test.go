package service

import (
	"context"
	"encoding/json"
	"errors"
	"expvar"
	"strconv"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/google/uuid"
)

// prefixSealer "seals" by prefixing the associated data, so a token opened for another connection fails.
type prefixSealer struct{}

func (prefixSealer) Seal(plain, ad []byte) ([]byte, error) {
	return append(append([]byte{}, ad...), plain...), nil
}
func (prefixSealer) Open(sealed []byte, _ int, ad []byte) ([]byte, error) {
	if len(sealed) < len(ad) || string(sealed[:len(ad)]) != string(ad) {
		return nil, errors.New("open failed")
	}
	return sealed[len(ad):], nil
}

type credentialStore struct {
	conn  Connection
	token string
	err   error
	calls int
}

func (s *credentialStore) ConnectionCredential(_ context.Context, id string) (Connection, *Sealed, error) {
	s.calls++
	if s.err != nil {
		return Connection{}, nil, s.err
	}
	if s.token == "" {
		return s.conn, nil, nil
	}
	sealed, _ := prefixSealer{}.Seal([]byte(s.token), connectionAD(id))
	return s.conn, &Sealed{Ciphertext: sealed, KeyVersion: 1}, nil
}

type profileLookup struct {
	name, picture string
	token, user   string
	err           error
	block         bool
	calls         int
}

func (l *profileLookup) SenderProfile(ctx context.Context, token, user string) (plugin.Profile, error) {
	l.calls++
	l.token, l.user = token, user
	if l.block {
		<-ctx.Done()
		return plugin.Profile{}, ctx.Err()
	}
	return plugin.Profile{Name: l.name, PictureURL: l.picture}, l.err
}

type capturePublisher struct {
	key     string
	payload []byte
}

func (p *capturePublisher) Publish(_ context.Context, key string, payload []byte) error {
	p.key, p.payload = key, payload
	return nil
}

func inboundFacebook() messaging.MessageReceived {
	return messaging.MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: "tenant", OccurredAt: time.Now()}, Platform: "facebook", ConnectionID: uuid.NewString(), ConnectionVersion: 1, AccountID: "page", ConversationKey: "psid", SourceIdentity: "message:1", Text: "hello", Sender: "psid", Recipient: "page", Direction: "inbound", SourceAt: time.Now(), Acquisition: "webhook", Purpose: "live"}
}

func newNames(e messaging.MessageReceived, lookup *profileLookup) (*SenderNames, *credentialStore) {
	store := &credentialStore{conn: Connection{ID: e.ConnectionID, Platform: "facebook", AccountID: "page"}, token: "page-token"}
	return &SenderNames{Store: store, Sealer: prefixSealer{}, Lookup: lookup}, store
}

func TestPublishAddsFacebookSenderNameAndCachesIt(t *testing.T) {
	e := inboundFacebook()
	lookup := &profileLookup{name: "Nguyễn Văn A"}
	names, store := newNames(e, lookup)
	payload, _ := json.Marshal(e)
	p := &capturePublisher{}
	if err := Publish(context.Background(), p, names, nil, payload); err != nil {
		t.Fatal(err)
	}
	var got messaging.MessageReceived
	if json.Unmarshal(p.payload, &got) != nil || got.SenderName != "Nguyễn Văn A" || got.Identity() != e.Identity() || p.key != e.Key() {
		t.Fatal("published event", string(p.payload))
	}
	if lookup.token != "page-token" || lookup.user != "psid" {
		t.Fatal("lookup must use the connection's Page token and the PSID")
	}
	// A second message from the same customer reuses the cached name without DB or Graph calls.
	if err := Publish(context.Background(), p, names, nil, payload); err != nil || lookup.calls != 1 || store.calls != 1 {
		t.Fatal("cache miss", lookup.calls, store.calls)
	}
}

func TestPublishWithoutNameWhenLookupFails(t *testing.T) {
	for name, c := range map[string]struct {
		setup    func(*SenderNames, *credentialStore, *profileLookup)
		category string
		// Definitive failures are cached per sender; slow ones are left to the breaker.
		cached bool
	}{
		"graph 400": {func(_ *SenderNames, _ *credentialStore, l *profileLookup) {
			l.err = &plugin.ProviderError{Category: "transport", Code: "100", Status: 400}
		}, "graph_400", true},
		"graph 503": {func(_ *SenderNames, _ *credentialStore, l *profileLookup) {
			l.err = &plugin.ProviderError{Category: "transport", Code: "2", Status: 503, Unknown: true}
		}, "graph_503", false},
		"network": {func(_ *SenderNames, _ *credentialStore, l *profileLookup) {
			l.err = &plugin.ProviderError{Category: "transport", Code: "network", Unknown: true}
		}, "graph_network", false},
		"timeout": {func(s *SenderNames, _ *credentialStore, l *profileLookup) {
			l.block, s.Timeout = true, 20*time.Millisecond
		}, NameFailureTimeout, false},
		"no credential":    {func(_ *SenderNames, c *credentialStore, _ *profileLookup) { c.token = "" }, NameFailureCredential, true},
		"store error":      {func(_ *SenderNames, c *credentialStore, _ *profileLookup) { c.err = errors.New("db") }, NameFailureCredential, true},
		"other connection": {func(_ *SenderNames, c *credentialStore, _ *profileLookup) { c.conn.AccountID = "other-page" }, NameFailureCredential, true},
		"unreadable":       {func(s *SenderNames, _ *credentialStore, _ *profileLookup) { s.Sealer = brokenSealer{} }, NameFailureCredential, true},
	} {
		e := inboundFacebook()
		lookup := &profileLookup{name: "Nguyễn Văn A"}
		names, store := newNames(e, lookup)
		c.setup(names, store, lookup)
		payload, _ := json.Marshal(e)
		p := &capturePublisher{}
		start := time.Now()
		if err := Publish(context.Background(), p, names, nil, payload); err != nil || string(p.payload) != string(payload) {
			t.Fatal(name, "must publish the stored payload unchanged", err)
		}
		if time.Since(start) > time.Second {
			t.Fatal(name, "lookup not bounded")
		}
		if got := counter(names, c.category); got != 1 {
			t.Fatal(name, "failure category not counted", c.category, got)
		}
		calls := store.calls
		_ = Publish(context.Background(), p, names, nil, payload)
		if (store.calls == calls) != c.cached {
			t.Fatal(name, "cached =", store.calls == calls, "want", c.cached)
		}
	}
}

func counter(names *SenderNames, category string) int64 {
	if v, ok := names.Failures.Get(category).(*expvar.Int); ok {
		return v.Value()
	}
	return 0
}

func TestSenderNameBreakerBoundsRelayDelay(t *testing.T) {
	e := inboundFacebook()
	lookup := &profileLookup{block: true}
	names, _ := newNames(e, lookup)
	names.Timeout = 30 * time.Millisecond
	start := time.Now()
	// A burst of distinct new senders while Graph hangs: only the first BreakerThreshold lookups wait.
	for i := 0; i < 100; i++ {
		v := e
		v.Sender = "psid-" + strconv.Itoa(i)
		if got := names.Enrich(context.Background(), v); got.SenderName != "" {
			t.Fatal("name from a hanging lookup")
		}
	}
	elapsed := time.Since(start)
	if lookup.calls != SenderNameBreakerThreshold {
		t.Fatal("breaker did not open", lookup.calls)
	}
	// Unbounded, this burst would take 100 × 30ms = 3s.
	if elapsed > time.Duration(SenderNameBreakerThreshold+10)*names.Timeout {
		t.Fatal("relay delay not bounded", elapsed)
	}
	if counter(names, NameFailureTimeout) != SenderNameBreakerThreshold || counter(names, NameFailureBreakerOpen) != 100-SenderNameBreakerThreshold {
		t.Fatal("counters", counter(names, NameFailureTimeout), counter(names, NameFailureBreakerOpen))
	}
}

func TestSenderNameCredentialFailuresDoNotResetBreaker(t *testing.T) {
	e := inboundFacebook()
	lookup := &profileLookup{block: true}
	names, _ := newNames(e, lookup)
	names.Timeout = 20 * time.Millisecond
	// One sender of a connection whose credential does not match for every Graph timeout: the timeouts must still
	// open the breaker.
	for i := 0; i < 2*SenderNameBreakerThreshold; i++ {
		v := e
		v.Sender = "psid-" + strconv.Itoa(i)
		names.Enrich(context.Background(), v)
		bad := e
		bad.AccountID = "other-page"
		bad.Sender = "bad-" + strconv.Itoa(i)
		names.Enrich(context.Background(), bad)
	}
	if lookup.calls != SenderNameBreakerThreshold {
		t.Fatal("credential failures kept the breaker closed", lookup.calls)
	}
	if counter(names, NameFailureCredential) == 0 {
		t.Fatal("credential failures not counted")
	}
}

func TestSenderNameBreakerRecoversAfterCooldown(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	e := inboundFacebook()
	lookup := &profileLookup{err: &plugin.ProviderError{Category: "transport", Code: "network", Unknown: true}}
	names, _ := newNames(e, lookup)
	names.Now = func() time.Time { return now }
	sender := func(i int) messaging.MessageReceived {
		v := e
		v.Sender = "psid-" + strconv.Itoa(i)
		return v
	}
	for i := 0; i < SenderNameBreakerThreshold+3; i++ {
		names.Enrich(context.Background(), sender(i))
	}
	if lookup.calls != SenderNameBreakerThreshold {
		t.Fatal("breaker did not open", lookup.calls)
	}
	// After the cooldown a trial lookup runs; a failure reopens the breaker at once.
	now = now.Add(SenderNameBreakerCooldown)
	names.Enrich(context.Background(), sender(100))
	names.Enrich(context.Background(), sender(101))
	if lookup.calls != SenderNameBreakerThreshold+1 {
		t.Fatal("trial lookup", lookup.calls)
	}
	// Graph recovers: the next trial succeeds and closes the breaker, and the senders skipped while it was open
	// were not cached as nameless, so they get their names.
	now = now.Add(SenderNameBreakerCooldown)
	lookup.err, lookup.name = nil, "Nguyễn Văn A"
	if got := names.Enrich(context.Background(), sender(0)); got.SenderName != "Nguyễn Văn A" {
		t.Fatal("recovered lookup", got.SenderName)
	}
	if got := names.Enrich(context.Background(), sender(SenderNameBreakerThreshold+1)); got.SenderName != "Nguyễn Văn A" {
		t.Fatal("skipped sender must be looked up after recovery")
	}
	// Definitive failures (a revoked Page token) never open the breaker for other Pages.
	lookup.err = &plugin.ProviderError{Category: "auth_expired", Code: "190", Status: 400}
	for i := 200; i < 200+2*SenderNameBreakerThreshold; i++ {
		names.Enrich(context.Background(), sender(i))
	}
	if names.breakerOpen() {
		t.Fatal("4xx opened the breaker")
	}
}

type brokenSealer struct{ prefixSealer }

func (brokenSealer) Open([]byte, int, []byte) ([]byte, error) { return nil, errors.New("bad key") }

func TestSenderNamesSkipsOtherEvents(t *testing.T) {
	keep := inboundFacebook()
	keep.SenderName = "Already"
	echo := inboundFacebook()
	echo.Direction = messaging.DirectionOutbound
	tg := inboundFacebook()
	tg.Platform = "telegram"
	history := inboundFacebook()
	history.Purpose = "history"
	reconciliation := inboundFacebook()
	reconciliation.Purpose = "reconciliation"
	for name, e := range map[string]messaging.MessageReceived{"named": keep, "echo": echo, "telegram": tg, "history": history, "reconciliation": reconciliation} {
		lookup := &profileLookup{name: "X"}
		names, _ := newNames(e, lookup)
		if got := names.Enrich(context.Background(), e); got.SenderName != e.SenderName || lookup.calls != 0 {
			t.Fatal(name, "must not look up")
		}
	}
	var none *SenderNames
	if got := none.Enrich(context.Background(), inboundFacebook()); got.SenderName != "" {
		t.Fatal("nil resolver")
	}
}

func TestSenderNamesCacheExpiresAndIsBounded(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	e := inboundFacebook()
	lookup := &profileLookup{name: "An"}
	names, _ := newNames(e, lookup)
	names.Now = func() time.Time { return now }
	names.MaxEntries = 2
	names.Enrich(context.Background(), e)
	now = now.Add(SenderNameTTL + time.Second)
	lookup.name = "An Renamed"
	if got := names.Enrich(context.Background(), e); got.SenderName != "An Renamed" || lookup.calls != 2 {
		t.Fatal("expired entry reused", got.SenderName)
	}
	for _, psid := range []string{"a", "b", "c", "d"} {
		other := e
		other.Sender = psid
		names.Enrich(context.Background(), other)
	}
	if len(names.cache) > 2 {
		t.Fatal("cache unbounded", len(names.cache))
	}
}

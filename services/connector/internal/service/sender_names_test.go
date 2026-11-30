package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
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
	name, token, user string
	err               error
	block             bool
	calls             int
}

func (l *profileLookup) SenderName(ctx context.Context, token, user string) (string, error) {
	l.calls++
	l.token, l.user = token, user
	if l.block {
		<-ctx.Done()
		return "", ctx.Err()
	}
	return l.name, l.err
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
	if err := Publish(context.Background(), p, names, payload); err != nil {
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
	if err := Publish(context.Background(), p, names, payload); err != nil || lookup.calls != 1 || store.calls != 1 {
		t.Fatal("cache miss", lookup.calls, store.calls)
	}
}

func TestPublishWithoutNameWhenLookupFails(t *testing.T) {
	for name, setup := range map[string]func(*SenderNames, *credentialStore, *profileLookup){
		"graph error": func(_ *SenderNames, _ *credentialStore, l *profileLookup) { l.err = errors.New("graph down") },
		"timeout": func(s *SenderNames, _ *credentialStore, l *profileLookup) {
			l.block, s.Timeout = true, 20*time.Millisecond
		},
		"no credential":    func(_ *SenderNames, c *credentialStore, _ *profileLookup) { c.token = "" },
		"store error":      func(_ *SenderNames, c *credentialStore, _ *profileLookup) { c.err = errors.New("db") },
		"other connection": func(_ *SenderNames, c *credentialStore, _ *profileLookup) { c.conn.AccountID = "other-page" },
		"unreadable":       func(s *SenderNames, _ *credentialStore, _ *profileLookup) { s.Sealer = brokenSealer{} },
	} {
		e := inboundFacebook()
		lookup := &profileLookup{name: "Nguyễn Văn A"}
		names, store := newNames(e, lookup)
		setup(names, store, lookup)
		payload, _ := json.Marshal(e)
		p := &capturePublisher{}
		start := time.Now()
		if err := Publish(context.Background(), p, names, payload); err != nil || string(p.payload) != string(payload) {
			t.Fatal(name, "must publish the stored payload unchanged", err)
		}
		if time.Since(start) > time.Second {
			t.Fatal(name, "lookup not bounded")
		}
		// The failure is cached too, so the next message does not retry immediately.
		calls := store.calls
		_ = Publish(context.Background(), p, names, payload)
		if store.calls != calls {
			t.Fatal(name, "failure not cached")
		}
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
	for name, e := range map[string]messaging.MessageReceived{"named": keep, "echo": echo, "telegram": tg} {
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

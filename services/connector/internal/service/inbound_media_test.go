package service

import (
	"bytes"
	"context"
	"encoding/json"
	"expvar"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	mediav1 "github.com/TruongHoang2004/Hexta/packages/shared/gen/go/media/v1"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/facebook"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/telegram"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/secret"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	fbImageURL  = "https://scontent.fbcdn.net/v/private-image.jpg?sig=abc"
	fbFileURL   = "https://cdn.fbsbx.com/v/private-file.pdf?sig=def"
	fbAvatarURL = "https://platform-lookaside.fbsbx.com/platform/profilepic/?psid=1&sig=ghi"
	botToken    = "123456:AAFixtureSecretPart_abcdefghijklmnopq"
)

func testSealer(t *testing.T) *secret.Sealer {
	t.Helper()
	s, err := secret.NewSealer(strings.Repeat("cd", 32), 1)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// fakeMedia is an idempotent IngestRemote: one media id per (tenant, idempotency key), like the media service.
type fakeMedia struct {
	mu    sync.Mutex
	reqs  []*mediav1.IngestRemoteRequest
	ids   map[string]string
	err   error
	block bool
	badID bool
}

func (f *fakeMedia) IngestRemote(ctx context.Context, in *mediav1.IngestRemoteRequest, _ ...grpc.CallOption) (*mediav1.Media, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, in)
	err, block, badID := f.err, f.block, f.badID
	if f.ids == nil {
		f.ids = map[string]string{}
	}
	key := in.TenantId + "/" + in.IdempotencyKey
	if f.ids[key] == "" {
		f.ids[key] = uuid.NewString()
	}
	id := f.ids[key]
	f.mu.Unlock()
	if block {
		<-ctx.Done()
		return nil, status.Error(codes.DeadlineExceeded, "deadline")
	}
	if err != nil {
		return nil, err
	}
	if badID {
		id = "not-a-uuid"
	}
	return &mediav1.Media{Id: id, Kind: in.Kind, Status: mediav1.Status_STATUS_PENDING}, nil
}

func (f *fakeMedia) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.reqs)
}

type fakeBot struct {
	files     map[string]plugin.BotFile
	photos    []plugin.PhotoSize
	err       error
	getFile   int
	getPhotos int
	tokens    []string
}

func (b *fakeBot) GetFile(_ context.Context, token, fileID string) (plugin.BotFile, error) {
	b.getFile++
	b.tokens = append(b.tokens, token)
	if b.err != nil {
		return plugin.BotFile{}, b.err
	}
	f, ok := b.files[fileID]
	if !ok {
		return plugin.BotFile{}, &plugin.ProviderError{Category: "transport", Code: "400"}
	}
	return f, nil
}

func (b *fakeBot) GetUserProfilePhotos(_ context.Context, token, _ string) ([]plugin.PhotoSize, error) {
	b.getPhotos++
	b.tokens = append(b.tokens, token)
	if b.err != nil {
		return nil, b.err
	}
	return b.photos, nil
}

func (b *fakeBot) FileURL(token, path string) string {
	return "https://api.telegram.org/file/bot" + token + "/" + path
}

// sealedCredentials returns the connection's bot token sealed with the real sealer.
type sealedCredentials struct {
	conn   Connection
	sealer *secret.Sealer
	token  string
	calls  int
}

func (s *sealedCredentials) ConnectionCredential(_ context.Context, id string) (Connection, *Sealed, error) {
	s.calls++
	if s.token == "" {
		return s.conn, nil, nil
	}
	sealed, _ := s.sealer.Seal([]byte(s.token), connectionAD(id))
	return s.conn, &Sealed{Ciphertext: sealed, KeyVersion: s.sealer.Version}, nil
}

func mediaEventFor(platform string, kinds ...string) messaging.MessageReceived {
	now := time.Now()
	e := messaging.MessageReceived{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: uuid.NewString(), OccurredAt: now}, Platform: platform, ConnectionID: uuid.NewString(), ConnectionVersion: 1, AccountID: "page", ConversationKey: "customer", SourceIdentity: "message:m1", Sender: "customer", Recipient: "page", Direction: "inbound", SourceAt: now, Acquisition: "webhook", Purpose: "live", UnsupportedMedia: kinds}
	if platform == events.PlatformTelegram {
		e.AccountID, e.Recipient, e.Sender, e.ConversationKey, e.SourceIdentity = "123456", "123456", "42", "42", "message:42:7"
	}
	return e
}

// storedPayload seals refs for e the way InboundService and Accept do.
func storedPayload(t *testing.T, sealer *secret.Sealer, e messaging.MessageReceived, refs []plugin.RemoteMedia) []byte {
	t.Helper()
	in := &InboundService{Sealer: sealer, KeyVersion: sealer.Version}
	items := []plugin.Item{{AccountID: e.AccountID, Event: e, Media: refs}}
	in.sealMedia(items)
	payload, err := MarshalOutbox(e, items[0].SealedMedia)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func published(t *testing.T, p *capturePublisher) messaging.MessageReceived {
	t.Helper()
	var got messaging.MessageReceived
	if err := json.Unmarshal(p.payload, &got); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(p.payload, []byte("connector_media")) || bytes.Contains(p.payload, []byte("ciphertext")) {
		t.Fatal("private field published", string(p.payload))
	}
	for _, secretValue := range []string{fbImageURL, fbFileURL, fbAvatarURL, botToken, "file-id"} {
		if bytes.Contains(p.payload, []byte(secretValue)) {
			t.Fatal("remote reference published")
		}
	}
	if err := got.Validate(); err != nil {
		t.Fatal("published event invalid", err)
	}
	return got
}

func mediaCounter(m *InboundMedia, category string) int64 {
	if v, ok := m.Failures.Get(category).(*expvar.Int); ok {
		return v.Value()
	}
	return 0
}

type captureStore struct{ items []plugin.Item }

func (s *captureStore) Accept(_ context.Context, _, _, _ string, items []plugin.Item, _ time.Time) error {
	s.items = items
	return nil
}

func TestInboundSealsMediaReferencesWithoutPlaintext(t *testing.T) {
	registry, err := plugin.NewRegistry(facebook.FacebookPlugin{}, telegram.TelegramPlugin{})
	if err != nil {
		t.Fatal(err)
	}
	sealer := testSealer(t)
	body := []byte(`{"object":"page","entry":[{"id":"p1","messaging":[{"sender":{"id":"u"},"recipient":{"id":"p1"},"timestamp":1700000000000,"message":{"mid":"m1","attachments":[{"type":"image","payload":{"url":"` + fbImageURL + `"}},{"type":"file","payload":{"url":"` + fbFileURL + `"}}]}}]}]}`)

	store := &captureStore{}
	in := &InboundService{Registry: registry, Store: store, Sealer: sealer, KeyVersion: sealer.Version}
	if err := in.Receive(context.Background(), "app", "facebook", body); err != nil {
		t.Fatal(err)
	}
	item := store.items[0]
	if item.Media != nil || item.SealedMedia == nil || item.SealedMedia.KeyVersion != 1 {
		t.Fatal("references must reach Accept sealed only", item.Media, item.SealedMedia)
	}
	e := item.Event
	payload, err := MarshalOutbox(e, item.SealedMedia)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(payload, []byte("fbcdn")) || bytes.Contains(payload, []byte("fbsbx")) || !bytes.Contains(payload, []byte(`"connector_media":{"ciphertext":`)) {
		t.Fatal("stored payload", string(payload))
	}
	var stored OutboxPayload
	if err := json.Unmarshal(payload, &stored); err != nil || stored.SourceIdentity != e.SourceIdentity || stored.ConnectorMedia == nil {
		t.Fatal("payload round trip", err)
	}
	refs, err := openMedia(sealer, stored.ConnectorMedia, stored.MessageReceived)
	if err != nil || len(refs) != 2 || refs[0] != (plugin.RemoteMedia{Index: 0, Kind: "image", URL: fbImageURL}) || refs[1] != (plugin.RemoteMedia{Index: 1, Kind: "file", URL: fbFileURL}) {
		t.Fatal("sealing round trip", refs, err)
	}
	// Bound to the message: the same ciphertext does not open for another message.
	other := stored.MessageReceived
	other.SourceIdentity = "message:m2"
	if _, err := openMedia(sealer, stored.ConnectorMedia, other); err == nil {
		t.Fatal("ciphertext opened for another message")
	}

	// Without a sealer, no references are stored and the payload is the plain event.
	store = &captureStore{}
	in = &InboundService{Registry: registry, Store: store}
	if err := in.Receive(context.Background(), "app", "facebook", body); err != nil {
		t.Fatal(err)
	}
	if store.items[0].Media != nil || store.items[0].SealedMedia != nil {
		t.Fatal("references stored without sealing")
	}
	plain, _ := MarshalOutbox(store.items[0].Event, nil)
	legacy, _ := json.Marshal(store.items[0].Event)
	if !bytes.Equal(plain, legacy) {
		t.Fatal("payload without references must equal the plain event", string(plain))
	}

	// Telegram references are sealed after the connection binds the account.
	store = &captureStore{}
	in = &InboundService{Registry: registry, Store: store, Sealer: sealer, KeyVersion: sealer.Version}
	update := []byte(`{"update_id":1,"message":{"message_id":7,"date":1700000000,"from":{"id":42},"chat":{"id":42,"type":"private"},"document":{"file_id":"file-id","file_name":"invoice.pdf"}}}`)
	if err := in.ReceiveConnection(context.Background(), Connection{ID: uuid.NewString(), Platform: "telegram", AccountID: "123456", AppID: "telegram"}, update); err != nil {
		t.Fatal(err)
	}
	tg := store.items[0]
	refs, err = openMedia(sealer, &ConnectorMedia{Ciphertext: tg.SealedMedia.Ciphertext, KeyVersion: tg.SealedMedia.KeyVersion}, tg.Event)
	if err != nil || len(refs) != 1 || refs[0].FileID != "file-id" || refs[0].Filename != "invoice.pdf" || tg.Event.AccountID != "123456" {
		t.Fatal("telegram sealing", refs, err)
	}
}

func TestPublishRegistersAttachmentsWithStableKeys(t *testing.T) {
	sealer := testSealer(t)
	e := mediaEventFor("facebook", "image", "audio", "file") // no profile picture given: no avatar
	payload := storedPayload(t, sealer, e, []plugin.RemoteMedia{{Index: 0, Kind: "image", URL: fbImageURL}, {Index: 2, Kind: "file", URL: fbFileURL}})
	client := &fakeMedia{}
	media := &InboundMedia{Media: client, Sealer: sealer}
	p := &capturePublisher{}
	if err := Publish(context.Background(), p, nil, media, payload); err != nil {
		t.Fatal(err)
	}
	got := published(t, p)
	if len(got.Media) != 2 || got.Media[0].Kind != "image" || got.Media[1].Kind != "file" || len(got.UnsupportedMedia) != 3 || got.Text != "" || p.key != e.Key() || got.SenderAvatarMediaID != "" {
		t.Fatalf("published media %+v", got.Media)
	}
	want := []struct {
		key  string
		kind mediav1.Kind
		url  string
	}{{events.Hash(e.ConnectionID, e.SourceIdentity, "0"), mediav1.Kind_KIND_IMAGE, fbImageURL}, {events.Hash(e.ConnectionID, e.SourceIdentity, "2"), mediav1.Kind_KIND_FILE, fbFileURL}}
	for i, w := range want {
		r := client.reqs[i]
		if r.IdempotencyKey != w.key || r.Kind != w.kind || r.Url != w.url || r.TenantId != e.TenantID {
			t.Fatal("ingest request", i, r.IdempotencyKey, r.Kind)
		}
	}
	// A relay retry (for example after a Kafka failure) registers the same keys and publishes the same media ids.
	first := got.Media
	p2 := &capturePublisher{}
	if err := Publish(context.Background(), p2, nil, media, payload); err != nil {
		t.Fatal(err)
	}
	again := published(t, p2)
	if client.calls() != 4 || client.reqs[2].IdempotencyKey != want[0].key || client.reqs[3].IdempotencyKey != want[1].key || again.Media[0] != first[0] || again.Media[1] != first[1] {
		t.Fatal("retry changed identity", again.Media)
	}
}

func TestPublishSkipsAttachmentsOfEchoAndHistory(t *testing.T) {
	sealer := testSealer(t)
	for name, mutate := range map[string]func(*messaging.MessageReceived){
		"echo": func(e *messaging.MessageReceived) {
			e.Direction, e.Sender, e.Recipient = messaging.DirectionOutbound, "page", "customer"
		},
		"history": func(e *messaging.MessageReceived) { e.Purpose = "history" },
	} {
		e := mediaEventFor("facebook", "image")
		mutate(&e)
		payload := storedPayload(t, sealer, e, []plugin.RemoteMedia{{Index: 0, Kind: "image", URL: fbImageURL}})
		client := &fakeMedia{}
		p := &capturePublisher{}
		if err := Publish(context.Background(), p, nil, &InboundMedia{Media: client, Sealer: sealer}, payload); err != nil {
			t.Fatal(name, err)
		}
		if got := published(t, p); len(got.Media) != 0 || client.calls() != 0 || strings.Contains(string(p.payload), "connector_media") {
			t.Fatal(name, "the API ignores this event: nothing may be registered or leaked")
		}
	}
}

func TestPublishLegacyPayloadUnchanged(t *testing.T) {
	e := mediaEventFor("facebook", "image")
	e.Purpose = "history"
	payload, _ := json.Marshal(e)
	client := &fakeMedia{}
	p := &capturePublisher{}
	if err := Publish(context.Background(), p, nil, &InboundMedia{Media: client, Sealer: testSealer(t)}, payload); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(p.payload, payload) || client.calls() != 0 {
		t.Fatal("legacy payload must be relayed byte for byte", string(p.payload))
	}
	// Media disabled: a payload with sealed references is still published, as the plain event with placeholders.
	sealer := testSealer(t)
	stored := storedPayload(t, sealer, e, []plugin.RemoteMedia{{Index: 0, Kind: "image", URL: fbImageURL}})
	p = &capturePublisher{}
	if err := Publish(context.Background(), p, nil, nil, stored); err != nil {
		t.Fatal(err)
	}
	if got := published(t, p); len(got.Media) != 0 || len(got.UnsupportedMedia) != 1 {
		t.Fatal("disabled media", got.Media)
	}
	plain, _ := json.Marshal(e)
	if !bytes.Equal(p.payload, plain) {
		t.Fatal("private field must be stripped by re-marshaling the plain event")
	}
}

func TestPublishMediaFailureKeepsPlaceholders(t *testing.T) {
	sealer := testSealer(t)
	other, _ := secret.NewSealer(strings.Repeat("ef", 32), 1)
	cases := map[string]struct {
		setup    func(*InboundMedia, *fakeMedia)
		category string
	}{
		"media unavailable": {func(_ *InboundMedia, f *fakeMedia) { f.err = status.Error(codes.Unavailable, "down") }, "media_unavailable"},
		"host rejected":     {func(_ *InboundMedia, f *fakeMedia) { f.err = status.Error(codes.InvalidArgument, "host") }, "media_invalid_argument"},
		"timeout": {func(m *InboundMedia, f *fakeMedia) {
			f.block, m.CallTimeout = true, 20*time.Millisecond
		}, "media_timeout"},
		"invalid response": {func(_ *InboundMedia, f *fakeMedia) { f.badID = true }, MediaFailureInvalidResponse},
		"unseal error":     {func(m *InboundMedia, _ *fakeMedia) { m.Sealer = other }, MediaFailureUnseal},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			e := mediaEventFor("facebook", "image")
			// Facebook without a profile picture: attachments only, no avatar.
			payload := storedPayload(t, sealer, e, []plugin.RemoteMedia{{Index: 0, Kind: "image", URL: fbImageURL}})
			client := &fakeMedia{}
			media := &InboundMedia{Media: client, Sealer: sealer}
			c.setup(media, client)
			p := &capturePublisher{}
			start := time.Now()
			if err := Publish(context.Background(), p, nil, media, payload); err != nil {
				t.Fatal("media failure must not fail publication", err)
			}
			if time.Since(start) > time.Second {
				t.Fatal("media call not bounded")
			}
			got := published(t, p)
			if len(got.Media) != 0 || len(got.UnsupportedMedia) != 1 || got.UnsupportedMedia[0] != "image" {
				t.Fatal("placeholder only", got.Media)
			}
			if mediaCounter(media, c.category) != 1 {
				t.Fatal("failure not counted", c.category)
			}
		})
	}
}

func TestPublishMediaBudgetBoundsSlowCalls(t *testing.T) {
	sealer := testSealer(t)
	e := mediaEventFor("facebook", "image", "image", "image", "image")
	refs := []plugin.RemoteMedia{}
	for i := 0; i < 4; i++ {
		refs = append(refs, plugin.RemoteMedia{Index: i, Kind: "image", URL: fbImageURL})
	}
	payload := storedPayload(t, sealer, e, refs)
	client := &fakeMedia{block: true}
	media := &InboundMedia{Media: client, Sealer: sealer, CallTimeout: 40 * time.Millisecond, Budget: 60 * time.Millisecond, BreakerThreshold: 100}
	start := time.Now()
	if err := Publish(context.Background(), &capturePublisher{}, nil, media, payload); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 500*time.Millisecond {
		t.Fatal("budget not enforced", elapsed)
	}
	if client.calls() != 2 || mediaCounter(media, MediaFailureBudget) != 2 {
		t.Fatal("calls after the budget", client.calls(), mediaCounter(media, MediaFailureBudget))
	}
}

func TestMediaBreakerOpensAndRecovers(t *testing.T) {
	sealer := testSealer(t)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	client := &fakeMedia{err: status.Error(codes.Unavailable, "down")}
	media := &InboundMedia{Media: client, Sealer: sealer, Now: func() time.Time { return now }}
	e := mediaEventFor("facebook", "image")
	payload := storedPayload(t, sealer, e, []plugin.RemoteMedia{{Index: 0, Kind: "image", URL: fbImageURL}})
	for i := 0; i < 20; i++ {
		if err := Publish(context.Background(), &capturePublisher{}, nil, media, payload); err != nil {
			t.Fatal(err)
		}
	}
	if client.calls() != MediaBreakerThreshold || mediaCounter(media, MediaFailureBreakerOpen) != 20-MediaBreakerThreshold {
		t.Fatal("breaker did not open", client.calls())
	}
	// Definitive rejections (the service answered) never open it.
	now = now.Add(MediaBreakerCooldown)
	client.err = nil
	p := &capturePublisher{}
	if err := Publish(context.Background(), p, nil, media, payload); err != nil || len(published(t, p).Media) != 1 {
		t.Fatal("trial call after the cooldown", err)
	}
	client.err = status.Error(codes.InvalidArgument, "host")
	calls := client.calls()
	for i := 0; i < 10; i++ {
		_ = Publish(context.Background(), &capturePublisher{}, nil, media, payload)
	}
	if client.calls() != calls+10 {
		t.Fatal("definitive failures must not open the breaker")
	}
}

func TestPublishTelegramResolvesFilesAndAvatarOncePerDay(t *testing.T) {
	sealer := testSealer(t)
	day := time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC)
	e := mediaEventFor("telegram", "image", "file")
	payload := storedPayload(t, sealer, e, []plugin.RemoteMedia{{Index: 0, Kind: "image", FileID: "file-id"}, {Index: 1, Kind: "file", FileID: "big-file", Filename: "invoice.pdf"}})
	bot := &fakeBot{
		files:  map[string]plugin.BotFile{"file-id": {Path: "photos/file_1.jpg", Size: 100}, "big-file": {Path: "documents/file_2.pdf", Size: plugin.MaxTelegramFileBytes + 1}, "avatar-160": {Path: "profile_photos/file_3.jpg"}},
		photos: []plugin.PhotoSize{{FileID: "avatar-90", Width: 90}, {FileID: "avatar-640", Width: 640}, {FileID: "avatar-160", Width: 160}},
	}
	creds := &sealedCredentials{conn: Connection{ID: e.ConnectionID, Platform: "telegram", AccountID: "123456"}, sealer: sealer, token: botToken}
	client := &fakeMedia{}
	media := &InboundMedia{Media: client, Sealer: sealer, Store: creds, Bot: bot, Now: func() time.Time { return day }}
	p := &capturePublisher{}
	if err := Publish(context.Background(), p, nil, media, payload); err != nil {
		t.Fatal(err)
	}
	got := published(t, p)
	if len(got.Media) != 1 || got.Media[0].Kind != "image" || got.SenderAvatarMediaID == "" || mediaCounter(media, MediaFailureTelegramLarge) != 1 {
		t.Fatalf("telegram media %+v avatar %q", got.Media, got.SenderAvatarMediaID)
	}
	if creds.calls != 1 {
		t.Fatal("bot token must be read once per event", creds.calls)
	}
	for _, tok := range bot.tokens {
		if tok != botToken {
			t.Fatal("bot calls must use the connection's token")
		}
	}
	if len(client.reqs) != 2 || client.reqs[0].Url != "https://api.telegram.org/file/bot"+botToken+"/photos/file_1.jpg" || client.reqs[0].Kind != mediav1.Kind_KIND_IMAGE {
		t.Fatal("attachment ingest", client.reqs)
	}
	avatar := client.reqs[1]
	if avatar.Kind != mediav1.Kind_KIND_AVATAR || avatar.IdempotencyKey != events.Hash("avatar", e.ConnectionID, "42", "2026-12-01") || !strings.HasSuffix(avatar.Url, "/profile_photos/file_3.jpg") {
		t.Fatal("avatar ingest", avatar.Kind, avatar.Url)
	}

	// Later messages that day reuse the cached avatar without Telegram or media calls.
	text := mediaEventFor("telegram")
	text.ConnectionID, text.Text, text.SourceIdentity = e.ConnectionID, "hello", "message:42:8"
	textPayload, _ := json.Marshal(text)
	photos, files, ingests := bot.getPhotos, bot.getFile, client.calls()
	p = &capturePublisher{}
	if err := Publish(context.Background(), p, nil, media, textPayload); err != nil {
		t.Fatal(err)
	}
	if published(t, p).SenderAvatarMediaID != got.SenderAvatarMediaID || bot.getPhotos != photos || bot.getFile != files || client.calls() != ingests {
		t.Fatal("avatar not cached for the day")
	}
	// The next UTC day registers it again under a new key.
	day = day.Add(2 * time.Hour)
	if err := Publish(context.Background(), &capturePublisher{}, nil, media, textPayload); err != nil {
		t.Fatal(err)
	}
	if bot.getPhotos != photos+1 || client.reqs[len(client.reqs)-1].IdempotencyKey != events.Hash("avatar", e.ConnectionID, "42", "2026-12-02") {
		t.Fatal("avatar must refresh on a new day")
	}

	// A user without a profile photo is remembered for the day; history messages never fetch avatars.
	bot.photos = nil
	other := text
	other.Sender, other.ConversationKey = "43", "43"
	otherPayload, _ := json.Marshal(other)
	for i := 0; i < 3; i++ {
		_ = Publish(context.Background(), &capturePublisher{}, nil, media, otherPayload)
	}
	if bot.getPhotos != photos+2 {
		t.Fatal("no-photo result not cached", bot.getPhotos)
	}
	history := other
	history.Sender, history.Purpose = "44", "history"
	historyPayload, _ := json.Marshal(history)
	p = &capturePublisher{}
	_ = Publish(context.Background(), p, nil, media, historyPayload)
	if bot.getPhotos != photos+2 || !bytes.Equal(p.payload, historyPayload) {
		t.Fatal("history must not fetch avatars")
	}
}

func TestTelegramBreakerAndCredentialFailures(t *testing.T) {
	sealer := testSealer(t)
	e := mediaEventFor("telegram", "file")
	e.Sender = e.AccountID // no avatar lookup: only the attachment calls Telegram
	payload := storedPayload(t, sealer, e, []plugin.RemoteMedia{{Index: 0, Kind: "file", FileID: "file-id"}})
	bot := &fakeBot{err: &plugin.ProviderError{Category: "transport", Code: "502", Unknown: true}}
	creds := &sealedCredentials{conn: Connection{ID: e.ConnectionID, Platform: "telegram", AccountID: "123456"}, sealer: sealer, token: botToken}
	client := &fakeMedia{}
	media := &InboundMedia{Media: client, Sealer: sealer, Store: creds, Bot: bot}
	for i := 0; i < 10; i++ {
		p := &capturePublisher{}
		if err := Publish(context.Background(), p, nil, media, payload); err != nil || len(published(t, p).Media) != 0 {
			t.Fatal("telegram failure must publish placeholders", err)
		}
	}
	if bot.getFile != MediaBreakerThreshold || mediaCounter(media, "telegram_502") != MediaBreakerThreshold || mediaCounter(media, MediaFailureTelegramBreaker) != 10-MediaBreakerThreshold || client.calls() != 0 {
		t.Fatal("telegram breaker", bot.getFile, client.calls())
	}

	// A connection whose credential is missing or belongs to another account registers nothing.
	media = &InboundMedia{Media: client, Sealer: sealer, Store: &sealedCredentials{conn: Connection{ID: e.ConnectionID, Platform: "telegram", AccountID: "999"}, sealer: sealer, token: botToken}, Bot: &fakeBot{}}
	p := &capturePublisher{}
	if err := Publish(context.Background(), p, nil, media, payload); err != nil || len(published(t, p).Media) != 0 || mediaCounter(media, MediaFailureCredential) != 1 {
		t.Fatal("credential mismatch")
	}
}

func TestPublishFacebookAvatarFromProfileLookup(t *testing.T) {
	sealer := testSealer(t)
	e := mediaEventFor("facebook")
	e.Text = "hello"
	lookup := &profileLookup{name: "Jane", picture: fbAvatarURL}
	names, _ := newNames(e, lookup)
	client := &fakeMedia{}
	day := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	media := &InboundMedia{Media: client, Sealer: sealer, Now: func() time.Time { return day }}
	payload, _ := json.Marshal(e)
	p := &capturePublisher{}
	if err := Publish(context.Background(), p, names, media, payload); err != nil {
		t.Fatal(err)
	}
	got := published(t, p)
	if got.SenderName != "Jane" || got.SenderAvatarMediaID == "" || client.calls() != 1 {
		t.Fatal("facebook avatar", got.SenderName, got.SenderAvatarMediaID)
	}
	r := client.reqs[0]
	if r.Kind != mediav1.Kind_KIND_AVATAR || r.Url != fbAvatarURL || r.IdempotencyKey != events.Hash("avatar", e.ConnectionID, e.Sender, "2026-12-01") {
		t.Fatal("avatar request", r.Kind, r.IdempotencyKey)
	}
	// Same day: one Graph call and one registration in total.
	p = &capturePublisher{}
	_ = Publish(context.Background(), p, names, media, payload)
	if published(t, p).SenderAvatarMediaID != got.SenderAvatarMediaID || lookup.calls != 1 || client.calls() != 1 {
		t.Fatal("profile and avatar must be cached", lookup.calls, client.calls())
	}
	// A media failure for the avatar still publishes the name.
	client.err = status.Error(codes.Unavailable, "down")
	e2 := e
	e2.Sender, e2.ConversationKey = "psid-2", "psid-2"
	payload2, _ := json.Marshal(e2)
	p = &capturePublisher{}
	_ = Publish(context.Background(), p, names, media, payload2)
	if got := published(t, p); got.SenderName != "Jane" || got.SenderAvatarMediaID != "" {
		t.Fatal("avatar failure", got.SenderAvatarMediaID)
	}
}

func TestAvatarSize(t *testing.T) {
	for name, c := range map[string]struct {
		sizes []plugin.PhotoSize
		want  string
	}{
		"smallest at least 160": {[]plugin.PhotoSize{{FileID: "a", Width: 640}, {FileID: "b", Width: 160}, {FileID: "c", Width: 320}, {FileID: "d", Width: 90}}, "b"},
		"else the largest":      {[]plugin.PhotoSize{{FileID: "a", Width: 90}, {FileID: "b", Width: 120}}, "b"},
		"skips too large":       {[]plugin.PhotoSize{{FileID: "a", Width: 160, FileSize: plugin.MaxTelegramFileBytes + 1}, {FileID: "b", Width: 640}}, "b"},
		"none":                  {nil, ""},
	} {
		got, ok := avatarSize(c.sizes)
		if got.FileID != c.want || ok != (c.want != "") {
			t.Fatal(name, got.FileID)
		}
	}
}

func TestOpenMediaRejectsMisalignedReferences(t *testing.T) {
	sealer := testSealer(t)
	e := mediaEventFor("facebook", "image", "file")
	for name, refs := range map[string][]plugin.RemoteMedia{
		"index out of range": {{Index: 2, Kind: "image", URL: fbImageURL}},
		"not ascending":      {{Index: 1, Kind: "file", URL: fbFileURL}, {Index: 0, Kind: "image", URL: fbImageURL}},
		"placeholder kind":   {{Index: 0, Kind: "sticker", URL: fbImageURL}},
		"missing url":        {{Index: 0, Kind: "image", FileID: "x"}},
	} {
		plain, _ := json.Marshal(refs)
		ct, _ := sealer.Seal(plain, MediaAD(e.Platform, e.AccountID, e.SourceIdentity))
		if _, err := openMedia(sealer, &ConnectorMedia{Ciphertext: ct, KeyVersion: 1}, e); err == nil {
			t.Fatal(name, "accepted")
		}
	}
	if _, err := openMedia(nil, &ConnectorMedia{}, e); err == nil {
		t.Fatal("opened without a sealer")
	}
}

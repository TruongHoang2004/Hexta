package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	mediav1 "github.com/TruongHoang2004/Hexta/packages/shared/gen/go/media/v1"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const presignedURL = "https://r2.example/t/x/full.jpg?X-Amz-Signature=secret-signature"

// memOutbound mirrors the repository's attempt semantics in memory: claim once, a redelivered dispatching attempt
// becomes unknown, a rejected attempt records its outcome without a dispatch.
type memOutbound struct {
	conn     Connection
	cred     *Sealed
	attempts map[string]string
	results  []delivery.SendCompleted
}

func (m *memOutbound) BeginAttempt(_ context.Context, intent delivery.SendRequested, now time.Time, reject func(Connection, *Sealed) *AttemptOutcome) (*Dispatch, error) {
	if st, ok := m.attempts[intent.AttemptID]; ok {
		if st == "dispatching" {
			m.attempts[intent.AttemptID] = delivery.StatusUnknown
			m.results = append(m.results, delivery.SendCompleted{IntentID: intent.IntentID, Status: delivery.StatusUnknown, ErrorCategory: delivery.ErrorTransport, ErrorCode: "interrupted"})
		}
		return nil, nil
	}
	m.attempts[intent.AttemptID] = "dispatching"
	if o := reject(m.conn, m.cred); o != nil {
		m.attempts[intent.AttemptID] = o.Result.Status
		m.results = append(m.results, o.Result)
		return nil, nil
	}
	return &Dispatch{Connection: m.conn, Credential: *m.cred}, nil
}

func (m *memOutbound) FinishAttempt(_ context.Context, o AttemptOutcome) error {
	m.attempts[o.Result.AttemptID] = o.Result.Status
	m.results = append(m.results, o.Result)
	return nil
}

type fakeTextSender struct {
	texts int
	err   error
}

func (f *fakeTextSender) SendText(context.Context, string, string, string, string) (string, error) {
	f.texts++
	return "text-1", f.err
}

type fakeMediaSender struct {
	fakeTextSender
	media []plugin.OutboundMedia
	token string
}

func (f *fakeMediaSender) SendMedia(_ context.Context, _, token, _ string, m plugin.OutboundMedia) (string, error) {
	f.media = append(f.media, m)
	f.token = token
	return "media-1", f.err
}

type fakeMediaURLs struct {
	calls                 int
	tenant, id, kind, url string
	err                   error
	deadline              bool
}

func (f *fakeMediaURLs) SendURL(ctx context.Context, tenantID, mediaID, kind string) (string, string, error) {
	f.calls++
	f.tenant, f.id, f.kind = tenantID, mediaID, kind
	_, f.deadline = ctx.Deadline()
	return f.url, "photo.jpg", f.err
}

func outboundFixture(t *testing.T, sender plugin.TextSender, media MediaURLs) (*OutboundService, *memOutbound) {
	t.Helper()
	sealer := testSealer(t)
	conn := Connection{ID: uuid.NewString(), Version: 2, TenantID: uuid.NewString(), Platform: "telegram", AccountID: "123456", Enabled: true}
	ct, err := sealer.Seal([]byte(botToken), connectionAD(conn.ID))
	if err != nil {
		t.Fatal(err)
	}
	store := &memOutbound{conn: conn, cred: &Sealed{Ciphertext: ct, KeyVersion: sealer.Version}, attempts: map[string]string{}}
	return &OutboundService{Store: store, Senders: map[string]plugin.TextSender{"telegram": sender}, Media: media, Sealer: sealer}, store
}

func outboundIntent(c Connection, attachment *delivery.OutboundAttachment) delivery.SendRequested {
	now := time.Now().UTC()
	i := delivery.SendRequested{Meta: events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: c.TenantID, OccurredAt: now}, IntentID: uuid.NewString(), AttemptID: uuid.NewString(), ConnectionID: c.ID, ConnectionVersion: c.Version, Platform: c.Platform, AccountID: c.AccountID, RecipientID: "42", ExpiresAt: now.Add(10 * time.Minute)}
	if attachment != nil {
		i.Attachment = attachment
	} else {
		i.Text = "hello"
	}
	return i
}

func handle(t *testing.T, s *OutboundService, intent delivery.SendRequested) error {
	t.Helper()
	payload, err := json.Marshal(intent)
	if err != nil {
		t.Fatal(err)
	}
	return s.Handle(context.Background(), payload)
}

func TestOutboundMediaResolvesThenSendsOnce(t *testing.T) {
	provider := &fakeMediaSender{}
	urls := &fakeMediaURLs{url: presignedURL}
	s, store := outboundFixture(t, provider, urls)
	intent := outboundIntent(store.conn, &delivery.OutboundAttachment{MediaID: uuid.NewString(), Kind: "image"})
	for i := 0; i < 2; i++ {
		if err := handle(t, s, intent); err != nil {
			t.Fatal(err)
		}
	}
	if urls.tenant != intent.TenantID || urls.id != intent.Attachment.MediaID || urls.kind != "image" || !urls.deadline {
		t.Fatal("media lookup", urls)
	}
	if len(provider.media) != 1 || provider.texts != 0 || provider.media[0] != (plugin.OutboundMedia{Kind: "image", URL: presignedURL, Filename: "photo.jpg"}) || provider.token != botToken {
		t.Fatal("exactly one media call expected", provider.media, provider.texts)
	}
	if len(store.results) != 1 || store.results[0].Status != delivery.StatusSent || store.results[0].ProviderMessageID != "media-1" {
		t.Fatal("redelivery must not resend or add a result", store.results)
	}

	// The provider refusing the URL is a definitive failure, not unknown.
	provider.err = &plugin.ProviderError{Category: plugin.ErrorMediaRejected, Code: "400"}
	rejected := outboundIntent(store.conn, &delivery.OutboundAttachment{MediaID: uuid.NewString(), Kind: "file"})
	if err := handle(t, s, rejected); err != nil {
		t.Fatal(err)
	}
	if r := store.results[len(store.results)-1]; r.Status != delivery.StatusFailed || r.ErrorCategory != plugin.ErrorMediaRejected {
		t.Fatal("media_rejected outcome", r)
	}
	// A crash during the provider call is unknown on redelivery and never resent.
	crashed := outboundIntent(store.conn, &delivery.OutboundAttachment{MediaID: uuid.NewString(), Kind: "video"})
	store.attempts[crashed.AttemptID] = "dispatching"
	if err := handle(t, s, crashed); err != nil {
		t.Fatal(err)
	}
	if r := store.results[len(store.results)-1]; len(provider.media) != 2 || r.Status != delivery.StatusUnknown {
		t.Fatal("interrupted media attempt", r, len(provider.media))
	}
}

func TestOutboundMediaUnavailableFailsWithoutProviderCall(t *testing.T) {
	for name, c := range map[string]struct {
		urls MediaURLs
		code string
	}{
		"not ready": {&fakeMediaURLs{err: &MediaUnavailableError{Code: MediaCodeNotReady}}, MediaCodeNotReady},
		"not found": {&fakeMediaURLs{err: &MediaUnavailableError{Code: MediaCodeNotFound}}, MediaCodeNotFound},
		"disabled":  {nil, MediaCodeDisabled},
	} {
		t.Run(name, func(t *testing.T) {
			provider := &fakeMediaSender{}
			s, store := outboundFixture(t, provider, c.urls)
			intent := outboundIntent(store.conn, &delivery.OutboundAttachment{MediaID: uuid.NewString(), Kind: "image"})
			if err := handle(t, s, intent); err != nil {
				t.Fatal(err)
			}
			if len(provider.media) != 0 || provider.texts != 0 {
				t.Fatal("provider called", provider.media)
			}
			if len(store.results) != 1 || store.results[0].Status != delivery.StatusFailed || store.results[0].ErrorCategory != plugin.ErrorMediaUnavailable || store.results[0].ErrorCode != c.code || store.attempts[intent.AttemptID] != delivery.StatusFailed {
				t.Fatal("media_unavailable outcome", store.results)
			}
			if err := store.results[0].Validate(); err != nil {
				t.Fatal("result event invalid", err)
			}
		})
	}
}

func TestOutboundMediaTransportRetriesThenFails(t *testing.T) {
	provider := &fakeMediaSender{}
	urls := &fakeMediaURLs{err: errors.New("media service call failed")}
	s, store := outboundFixture(t, provider, urls)
	fresh := outboundIntent(store.conn, &delivery.OutboundAttachment{MediaID: uuid.NewString(), Kind: "image"})
	if err := handle(t, s, fresh); !errors.Is(err, ErrMediaRetry) {
		t.Fatal("a fresh intent is left for redelivery", err)
	}
	if len(store.attempts) != 0 || len(store.results) != 0 || len(provider.media) != 0 {
		t.Fatal("a retryable media failure must not claim the attempt", store.attempts)
	}
	// The same intent redelivered after media recovers is sent normally.
	urls.err, urls.url = nil, presignedURL
	if err := handle(t, s, fresh); err != nil || len(provider.media) != 1 {
		t.Fatal("redelivery after recovery", err, provider.media)
	}

	urls.err = errors.New("media service call failed")
	old := outboundIntent(store.conn, &delivery.OutboundAttachment{MediaID: uuid.NewString(), Kind: "image"})
	old.OccurredAt = old.OccurredAt.Add(-2 * OutboundMediaRetryWindow)
	if err := handle(t, s, old); err != nil {
		t.Fatal(err)
	}
	if r := store.results[len(store.results)-1]; r.IntentID != old.IntentID || r.Status != delivery.StatusFailed || r.ErrorCategory != plugin.ErrorMediaUnavailable || r.ErrorCode != MediaCodeTransport || len(provider.media) != 1 {
		t.Fatal("past the retry window a media outage fails definitively", r)
	}

	// Expired intents never ask media.
	calls := urls.calls
	expired := outboundIntent(store.conn, &delivery.OutboundAttachment{MediaID: uuid.NewString(), Kind: "image"})
	expired.OccurredAt = expired.OccurredAt.Add(-time.Hour)
	expired.ExpiresAt = time.Now().Add(-time.Second)
	if err := handle(t, s, expired); err != nil || urls.calls != calls || store.results[len(store.results)-1].ErrorCategory != delivery.ErrorExpired {
		t.Fatal("expired attachment intent", err, store.results)
	}
}

func TestOutboundTextUnchangedAndTextOnlyPlatform(t *testing.T) {
	provider := &fakeTextSender{}
	urls := &fakeMediaURLs{url: presignedURL}
	s, store := outboundFixture(t, provider, urls)
	text := outboundIntent(store.conn, nil)
	for i := 0; i < 2; i++ {
		if err := handle(t, s, text); err != nil {
			t.Fatal(err)
		}
	}
	if provider.texts != 1 || urls.calls != 0 || len(store.results) != 1 || store.results[0].Status != delivery.StatusSent || store.results[0].ProviderMessageID != "text-1" {
		t.Fatal("text path", provider.texts, store.results)
	}
	attachment := outboundIntent(store.conn, &delivery.OutboundAttachment{MediaID: uuid.NewString(), Kind: "image"})
	if err := handle(t, s, attachment); err != nil {
		t.Fatal(err)
	}
	if r := store.results[len(store.results)-1]; provider.texts != 1 || urls.calls != 0 || r.ErrorCategory != delivery.ErrorConnectionInactive || r.ErrorCode != "platform_unavailable" {
		t.Fatal("a platform without a media sender fails like an unconfigured platform", r)
	}
}

type fakeMediaReader struct {
	req  *mediav1.GetMediaRequest
	resp *mediav1.GetMediaResponse
	err  error
}

func (f *fakeMediaReader) GetMedia(_ context.Context, in *mediav1.GetMediaRequest, _ ...grpc.CallOption) (*mediav1.GetMediaResponse, error) {
	f.req = in
	return f.resp, f.err
}

func TestMediaSendURLs(t *testing.T) {
	tenant, id := uuid.NewString(), uuid.NewString()
	reader := &fakeMediaReader{}
	urls := &MediaSendURLs{Media: reader}
	ready := func(kind mediav1.Kind, variant string) *mediav1.GetMediaResponse {
		return &mediav1.GetMediaResponse{Media: []*mediav1.Media{{Id: id, Kind: kind, Status: mediav1.Status_STATUS_READY, Filename: "a.bin", Urls: map[string]string{variant: presignedURL}}}}
	}
	for _, c := range []struct {
		kind    string
		stored  mediav1.Kind
		variant string
	}{{"image", mediav1.Kind_KIND_IMAGE, "full"}, {"video", mediav1.Kind_KIND_VIDEO, "original"}, {"file", mediav1.Kind_KIND_FILE, "original"}} {
		reader.resp, reader.err = ready(c.stored, c.variant), nil
		url, name, err := urls.SendURL(context.Background(), tenant, id, c.kind)
		if err != nil || url != presignedURL || name != "a.bin" {
			t.Fatal("ready media", c, err)
		}
		if r := reader.req; r.TenantId != tenant || len(r.MediaIds) != 1 || r.MediaIds[0] != id || len(r.Variants) != 1 || r.Variants[0] != c.variant || r.UrlTtlSeconds != 3600 {
			t.Fatal("request shape", r)
		}
	}
	unavailable := func(code string, resp *mediav1.GetMediaResponse, err error, kind string) {
		t.Helper()
		reader.resp, reader.err = resp, err
		_, _, got := urls.SendURL(context.Background(), tenant, id, kind)
		var ue *MediaUnavailableError
		if !errors.As(got, &ue) || ue.Code != code {
			t.Fatal("want definitive", code, got)
		}
	}
	pending := ready(mediav1.Kind_KIND_IMAGE, "full")
	pending.Media[0].Status = mediav1.Status_STATUS_PROCESSING
	unavailable(MediaCodeNotReady, pending, nil, "image")
	failed := ready(mediav1.Kind_KIND_IMAGE, "full")
	failed.Media[0].Status = mediav1.Status_STATUS_FAILED
	unavailable(MediaCodeFailed, failed, nil, "image")
	unavailable(MediaCodeKindMismatch, ready(mediav1.Kind_KIND_FILE, "original"), nil, "video")
	unavailable(MediaCodeNoURL, ready(mediav1.Kind_KIND_IMAGE, "thumb"), nil, "image")
	unavailable(MediaCodeNotFound, &mediav1.GetMediaResponse{}, nil, "image")
	unavailable(MediaCodeNotFound, nil, status.Error(codes.NotFound, "missing"), "image")
	unavailable(MediaCodeRejected, nil, status.Error(codes.InvalidArgument, "bad"), "image")
	for _, code := range []codes.Code{codes.Unavailable, codes.DeadlineExceeded, codes.Internal} {
		reader.resp, reader.err = nil, status.Error(code, "dial tcp media:9090 "+presignedURL)
		_, _, err := urls.SendURL(context.Background(), tenant, id, "image")
		var ue *MediaUnavailableError
		if err == nil || errors.As(err, &ue) || strings.Contains(err.Error(), "secret-signature") {
			t.Fatal("transport errors are transient and sanitized", code, err)
		}
	}
}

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
	mediav1 "github.com/TruongHoang2004/Hexta/packages/shared/gen/go/media/v1"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Inbound media defaults. The relay is one serial loop shared by every tenant and each publish has a 10 s context,
// so every external call is short (MediaCallTimeout), one event spends at most MediaBudget on media, and a breaker
// per dependency (media service, Telegram) skips calls while it is slow or unavailable.
const (
	MediaCallTimeout       = 1500 * time.Millisecond
	MediaBudget            = 4 * time.Second
	MediaBreakerThreshold  = 5
	MediaBreakerCooldown   = 2 * time.Minute
	MediaAvatarMaxEntries  = 10000
	TelegramAvatarMinWidth = 160
)

// Failure categories counted in InboundMedia.Failures. They never contain a URL, file id, token or customer data.
// Media service errors are "media_<grpc code>" and Telegram errors "telegram_<HTTP status|network|read|decode>".
const (
	MediaFailureUnseal          = "unseal"
	MediaFailureCredential      = "credential"
	MediaFailureBudget          = "budget_exhausted"
	MediaFailureBreakerOpen     = "media_breaker_open"
	MediaFailureTelegramBreaker = "telegram_breaker_open"
	MediaFailureInvalidResponse = "media_invalid_response"
	MediaFailureTelegramTimeout = "telegram_timeout"
	MediaFailureTelegramLarge   = "telegram_too_large"
	MediaFailureTelegramError   = "telegram_error"
)

// MediaIngester is the part of the media service client the relay uses (mediav1.MediaServiceClient satisfies it).
type MediaIngester interface {
	IngestRemote(ctx context.Context, in *mediav1.IngestRemoteRequest, opts ...grpc.CallOption) (*mediav1.Media, error)
}

type avatarKey struct{ connection, sender string }
type avatarEntry struct {
	// id is "" for a definitive "no avatar today" (no photo, or rejected by media).
	id, day string
}

// breaker opens after Threshold consecutive slow or unavailable calls for Cooldown; then one trial call runs, and
// a failed trial reopens it at once. Any answered call closes it.
type breaker struct {
	failures  int
	openUntil time.Time
}

// InboundMedia registers a message's attachments and its sender's avatar with the media service, in the outbox
// relay just before publication (the same place and for the same reasons as SenderNames: no network I/O in
// Store.Accept, a fast webhook answer, and independent relay retries).
//
// Attachments: the sealed references stored with the outbox row are opened and each one is registered with
// IngestRemote under the key hash(connection, source identity, index). IngestRemote only inserts a job, and it is
// idempotent on that key, so a relay retry returns the same media ids. Telegram file ids are first resolved with
// getFile; the resulting URL contains the bot token and is passed only in the IngestRemote request.
//
// Avatars (live inbound messages only): Facebook uses the profile_pic read by SenderNames in its Graph call; Telegram
// uses getUserProfilePhotos (the smallest size at least TelegramAvatarMinWidth wide, else the largest) and getFile.
// The avatar is registered under hash("avatar", connection, sender, UTC day) and its media id is cached in memory
// for that day, so later messages that day need no calls.
//
// Every failure (unseal error, missing credential, Telegram or media error, timeout, open breaker, exhausted budget)
// leaves that attachment or avatar out; the event is still published with its placeholders. URLs, file ids, file
// names and tokens are never logged; Failures counts sanitized categories only.
type InboundMedia struct {
	Media  MediaIngester
	Sealer Sealer
	// Store reads Telegram bot credentials; Bot resolves Telegram files. With either nil, Telegram media is skipped.
	Store CredentialStore
	Bot   plugin.BotFiles
	// Zero values use the package defaults.
	CallTimeout, Budget, BreakerCooldown time.Duration
	BreakerThreshold, MaxAvatars         int
	Now                                  func() time.Time
	// Failures counts failed or skipped registrations by category; bootstrap publishes it through expvar.
	Failures expvar.Map

	mu       sync.Mutex
	media    breaker
	telegram breaker
	avatars  map[avatarKey]avatarEntry
}

func (m *InboundMedia) now() time.Time {
	if m.Now != nil {
		return m.Now()
	}
	return time.Now()
}

// mediaEvent is the state of one Enrich call: the event and its bot token, read at most once.
type mediaEvent struct {
	e         messaging.MessageReceived
	tokenRead bool
	token     string
}

// Enrich returns e with Media (in attachment order) and, for a live inbound message, SenderAvatarMediaID filled
// where registration succeeded. pictureURL is the sender's Facebook profile picture, or "". A nil receiver or a
// missing client returns e unchanged.
func (m *InboundMedia) Enrich(ctx context.Context, e messaging.MessageReceived, sealed *ConnectorMedia, pictureURL string) messaging.MessageReceived {
	if m == nil || m.Media == nil {
		return e
	}
	budget, cancel := context.WithTimeout(ctx, orDefault(m.Budget, MediaBudget))
	defer cancel()
	state := &mediaEvent{e: e}
	// The API stores only live inbound messages; registering echo or history attachments would leave objects that
	// nothing references.
	if sealed != nil && e.Direction == messaging.DirectionInbound && e.Purpose == "live" {
		e.Media = m.attachments(ctx, budget, state, sealed)
	}
	if id := m.avatar(ctx, budget, state, pictureURL); id != "" {
		e.SenderAvatarMediaID = id
	}
	return e
}

func (m *InboundMedia) attachments(parent, budget context.Context, st *mediaEvent, sealed *ConnectorMedia) []messaging.MediaItem {
	refs, err := openMedia(m.Sealer, sealed, st.e)
	if err != nil {
		m.Failures.Add(MediaFailureUnseal, 1)
		return nil
	}
	var items []messaging.MediaItem
	seen := map[string]bool{}
	for _, r := range refs {
		if len(items) >= messaging.MaxUnsupportedMedia {
			break
		}
		url, filename := r.URL, r.Filename
		if st.e.Platform == events.PlatformTelegram {
			if url = m.telegramURL(parent, budget, st, r.FileID); url == "" {
				continue
			}
		}
		id, _ := m.ingest(parent, budget, st.e.TenantID, mediaKind(r.Kind), events.Hash(st.e.ConnectionID, st.e.SourceIdentity, strconv.Itoa(r.Index)), url, filename)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		items = append(items, messaging.MediaItem{MediaID: id, Kind: r.Kind})
	}
	return items
}

func (m *InboundMedia) avatar(parent, budget context.Context, st *mediaEvent, pictureURL string) string {
	e := st.e
	if e.Direction != messaging.DirectionInbound || e.Purpose != "live" || e.Sender == "" || e.Sender == e.AccountID || e.SenderAvatarMediaID != "" {
		return ""
	}
	day := m.now().UTC().Format("2006-01-02")
	key := avatarKey{e.ConnectionID, e.Sender}
	if id, ok := m.cachedAvatar(key, day); ok {
		return id
	}
	url, definitive := "", false
	switch e.Platform {
	case events.PlatformFacebook:
		// No picture means SenderNames had none to give (no profile_pic, lookup failure or open breaker); nothing to
		// cache, since no call was made here.
		url = pictureURL
	case events.PlatformTelegram:
		url, definitive = m.telegramAvatarURL(parent, budget, st)
	}
	if url == "" {
		if definitive {
			m.rememberAvatar(key, avatarEntry{day: day})
		}
		return ""
	}
	id, definitive := m.ingest(parent, budget, e.TenantID, mediav1.Kind_KIND_AVATAR, events.Hash("avatar", e.ConnectionID, e.Sender, day), url, "")
	if id != "" || definitive {
		m.rememberAvatar(key, avatarEntry{id: id, day: day})
	}
	return id
}

// telegramAvatarURL returns the download URL of the sender's current profile photo. definitive reports that the
// user has no usable photo (as opposed to a failure that a later message may not hit).
func (m *InboundMedia) telegramAvatarURL(parent, budget context.Context, st *mediaEvent) (url string, definitive bool) {
	token := m.botToken(parent, budget, st)
	if token == "" || !m.allowTelegram() || !m.allowMedia() {
		return "", false
	}
	call, cancel := m.call(budget)
	sizes, err := m.Bot.GetUserProfilePhotos(call, token, st.e.Sender)
	expired := call.Err() != nil
	cancel()
	if !m.recordTelegram(parent, expired, err) {
		return "", false
	}
	photo, ok := avatarSize(sizes)
	if !ok {
		return "", true
	}
	if url = m.telegramURL(parent, budget, st, photo.FileID); url == "" {
		return "", false
	}
	return url, false
}

// avatarSize picks the smallest size at least TelegramAvatarMinWidth wide, else the largest, within the getFile limit.
func avatarSize(sizes []plugin.PhotoSize) (plugin.PhotoSize, bool) {
	var small, large plugin.PhotoSize
	for _, s := range sizes {
		if s.FileID == "" || s.FileSize > plugin.MaxTelegramFileBytes {
			continue
		}
		if s.Width >= TelegramAvatarMinWidth && (small.FileID == "" || s.Width < small.Width) {
			small = s
		}
		if large.FileID == "" || s.Width > large.Width {
			large = s
		}
	}
	if small.FileID != "" {
		return small, true
	}
	return large, large.FileID != ""
}

// telegramURL resolves a file id with getFile to the download URL (which contains the bot token), or "".
func (m *InboundMedia) telegramURL(parent, budget context.Context, st *mediaEvent, fileID string) string {
	token := m.botToken(parent, budget, st)
	if token == "" || !m.allowMedia() || !m.allowTelegram() {
		return ""
	}
	call, cancel := m.call(budget)
	file, err := m.Bot.GetFile(call, token, fileID)
	expired := call.Err() != nil
	cancel()
	if !m.recordTelegram(parent, expired, err) {
		return ""
	}
	if file.Size > plugin.MaxTelegramFileBytes {
		m.Failures.Add(MediaFailureTelegramLarge, 1)
		return ""
	}
	return m.Bot.FileURL(token, file.Path)
}

// botToken opens the connection's bot token once per event; "" when Telegram is not wired or the credential is
// unusable.
func (m *InboundMedia) botToken(parent, budget context.Context, st *mediaEvent) string {
	if st.tokenRead {
		return st.token
	}
	st.tokenRead = true
	if m.Store == nil || m.Bot == nil || m.Sealer == nil {
		return ""
	}
	if budget.Err() != nil {
		m.exhausted(parent)
		return ""
	}
	call, cancel := m.call(budget)
	defer cancel()
	c, sealed, err := m.Store.ConnectionCredential(call, st.e.ConnectionID)
	if err != nil || sealed == nil || c.Platform != st.e.Platform || c.AccountID != st.e.AccountID {
		if parent.Err() == nil {
			m.Failures.Add(MediaFailureCredential, 1)
		}
		return ""
	}
	token, err := m.Sealer.Open(sealed.Ciphertext, sealed.KeyVersion, connectionAD(c.ID))
	if err != nil {
		m.Failures.Add(MediaFailureCredential, 1)
		return ""
	}
	st.token = string(token)
	return st.token
}

// ingest registers one remote object and returns its media id, or "" and whether the failure is definitive (the
// media service answered and rejected it, so repeating the call cannot help).
func (m *InboundMedia) ingest(parent, budget context.Context, tenant string, kind mediav1.Kind, key, url, filename string) (string, bool) {
	if !m.allowMedia() {
		return "", false
	}
	if budget.Err() != nil {
		m.exhausted(parent)
		return "", false
	}
	call, cancel := m.call(budget)
	res, err := m.Media.IngestRemote(call, &mediav1.IngestRemoteRequest{TenantId: tenant, Kind: kind, IdempotencyKey: key, Url: url, FilenameHint: filename})
	expired := call.Err() != nil
	cancel()
	// A cancelled parent (shutdown) is not the media service's fault; neither count it nor feed the breaker.
	if parent.Err() != nil {
		return "", false
	}
	if err != nil {
		code := status.Code(err)
		if errors.Is(err, context.DeadlineExceeded) || expired {
			code = codes.DeadlineExceeded
		}
		slow := code == codes.DeadlineExceeded || code == codes.Unavailable || code == codes.Canceled || code == codes.Unknown || code == codes.Internal
		m.Failures.Add("media_"+grpcCategory(code), 1)
		m.record(&m.media, slow)
		return "", !slow
	}
	m.record(&m.media, false)
	if res == nil || !events.ValidUUID(res.GetId()) {
		m.Failures.Add(MediaFailureInvalidResponse, 1)
		return "", false
	}
	return res.GetId(), false
}

// recordTelegram feeds the Telegram breaker with a call outcome (expired: the call's context ran out) and counts a
// failure; it reports success.
func (m *InboundMedia) recordTelegram(parent context.Context, expired bool, err error) bool {
	if parent.Err() != nil {
		return false
	}
	if err == nil {
		m.record(&m.telegram, false)
		return true
	}
	category, slow := MediaFailureTelegramError, true
	var pe *plugin.ProviderError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || expired:
		category = MediaFailureTelegramTimeout
	case errors.As(err, &pe):
		category = "telegram_" + sanitizeCode(pe.Code)
		status, convErr := strconv.Atoi(pe.Code)
		slow = pe.Code == "network" || pe.Code == "read" || (convErr == nil && (status == 429 || status >= 500))
	case errors.Is(err, plugin.ErrInvalidCredential):
		category, slow = MediaFailureCredential, false
	default:
		// Invalid input rejected before any request: says nothing about Telegram's health.
		slow = false
	}
	m.Failures.Add(category, 1)
	m.record(&m.telegram, slow)
	return false
}

func (m *InboundMedia) call(budget context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(budget, orDefault(m.CallTimeout, MediaCallTimeout))
}

func (m *InboundMedia) exhausted(parent context.Context) {
	if parent.Err() == nil {
		m.Failures.Add(MediaFailureBudget, 1)
	}
}

func (m *InboundMedia) allowMedia() bool {
	if m.isOpen(&m.media) {
		m.Failures.Add(MediaFailureBreakerOpen, 1)
		return false
	}
	return true
}

func (m *InboundMedia) allowTelegram() bool {
	if m.isOpen(&m.telegram) {
		m.Failures.Add(MediaFailureTelegramBreaker, 1)
		return false
	}
	return true
}

func (m *InboundMedia) isOpen(b *breaker) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.now().Before(b.openUntil)
}

func (m *InboundMedia) record(b *breaker, slow bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slow {
		b.failures = 0
		return
	}
	b.failures++
	if b.failures >= orDefault(m.BreakerThreshold, MediaBreakerThreshold) {
		b.openUntil = m.now().Add(orDefault(m.BreakerCooldown, MediaBreakerCooldown))
	}
}

func (m *InboundMedia) cachedAvatar(key avatarKey, day string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.avatars[key]
	if !ok || entry.day != day {
		return "", false
	}
	return entry.id, true
}

func (m *InboundMedia) rememberAvatar(key avatarKey, entry avatarEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.avatars == nil {
		m.avatars = map[avatarKey]avatarEntry{}
	}
	limit := orDefault(m.MaxAvatars, MediaAvatarMaxEntries)
	if _, exists := m.avatars[key]; !exists && len(m.avatars) >= limit {
		for k, v := range m.avatars {
			if v.day != entry.day {
				delete(m.avatars, k)
			}
		}
		// Still full: drop arbitrary entries; a miss only costs one more idempotent registration.
		for k := range m.avatars {
			if len(m.avatars) < limit {
				break
			}
			delete(m.avatars, k)
		}
	}
	m.avatars[key] = entry
}

func mediaKind(kind string) mediav1.Kind {
	switch kind {
	case "image":
		return mediav1.Kind_KIND_IMAGE
	case "video":
		return mediav1.Kind_KIND_VIDEO
	}
	return mediav1.Kind_KIND_FILE
}

var grpcCategories = map[codes.Code]string{
	codes.Canceled: "canceled", codes.Unknown: "unknown", codes.InvalidArgument: "invalid_argument",
	codes.DeadlineExceeded: "timeout", codes.NotFound: "not_found", codes.AlreadyExists: "already_exists",
	codes.PermissionDenied: "permission_denied", codes.ResourceExhausted: "resource_exhausted",
	codes.FailedPrecondition: "failed_precondition", codes.Aborted: "aborted", codes.OutOfRange: "out_of_range",
	codes.Unimplemented: "unimplemented", codes.Internal: "internal", codes.Unavailable: "unavailable",
	codes.DataLoss: "data_loss", codes.Unauthenticated: "unauthenticated",
}

func grpcCategory(code codes.Code) string {
	if c, ok := grpcCategories[code]; ok {
		return c
	}
	return "other"
}

// sanitizeCode keeps a provider error code usable as a metric label: digits, lowercase letters and underscores.
func sanitizeCode(code string) string {
	if code == "" || len(code) > 16 {
		return "error"
	}
	for _, r := range code {
		if (r < '0' || r > '9') && (r < 'a' || r > 'z') && r != '_' {
			return "error"
		}
	}
	return code
}

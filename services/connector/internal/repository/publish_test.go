package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/plugintest"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/secret"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/service"
	"github.com/google/uuid"
)

// feedPlatform is the fake publish-only platform under a platform name the event contract knows. Without async it
// finishes in one step, like a Facebook feed post.
type feedPlatform struct {
	*plugintest.Publisher
	async                          bool
	prepareErr, commitErr, pollErr error
}

func (p *feedPlatform) Describe() plugin.Descriptor {
	d := p.Publisher.Describe()
	d.Platform = "facebook"
	return d
}
func (p *feedPlatform) Validate(plugin.PublishDraft) []plugin.PublishIssue { return nil }
func (p *feedPlatform) Prepare(ctx context.Context, c plugin.PublishCredential, d plugin.PublishDraft, s plugin.PublishState) (plugin.PublishState, time.Duration, error) {
	if c.Token != "page-token" {
		return nil, 0, errors.New("wrong token")
	}
	if p.prepareErr != nil || !p.async {
		return s, 0, p.prepareErr
	}
	return p.Publisher.Prepare(ctx, c, d, s)
}
func (p *feedPlatform) Commit(ctx context.Context, c plugin.PublishCredential, d plugin.PublishDraft, s plugin.PublishState) (plugin.PublishResult, error) {
	r, _ := p.Publisher.Commit(ctx, c, d, s)
	if p.commitErr != nil {
		return plugin.PublishResult{}, p.commitErr
	}
	if !p.async {
		r.Pending, r.ExternalID = false, "post-1"
	}
	return r, nil
}
func (p *feedPlatform) Poll(ctx context.Context, c plugin.PublishCredential, r plugin.PublishResult) (plugin.PublishResult, error) {
	if p.pollErr != nil {
		return plugin.PublishResult{}, p.pollErr
	}
	return p.Publisher.Poll(ctx, c, r)
}

type publishFixture struct {
	t        *testing.T
	store    *Store
	service  *service.PublishService
	platform *feedPlatform
	intent   publishing.PublishRequested
}

func newPublishFixture(t *testing.T) publishFixture {
	s, c := fixtureStore(t)
	ctx := context.Background()
	sealer, err := secret.NewSealer(strings.Repeat("0f", 32), 1)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := sealer.Seal([]byte("page-token"), []byte("connection:"+c.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Pool.Exec(ctx, "UPDATE connector.connections SET credential_ciphertext=$2,key_version=1 WHERE id=$1", c.ID, sealed); err != nil {
		t.Fatal(err)
	}
	if err = s.SyncChannels(ctx); err != nil {
		t.Fatal(err)
	}
	// Other tests share the database: leave nothing due.
	if _, err = s.Pool.Exec(ctx, "DELETE FROM connector.publish_jobs"); err != nil {
		t.Fatal(err)
	}
	// Messaging tests count every other topic in the outbox.
	t.Cleanup(func() {
		if _, err := s.Pool.Exec(ctx, "DELETE FROM connector.outbound_events WHERE topic=$1", publishing.PublishCompletedTopic); err != nil {
			t.Error(err)
		}
	})
	platform := &feedPlatform{Publisher: &plugintest.Publisher{}}
	registry, err := plugin.NewRegistry(platform)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	intent := publishing.PublishRequested{Meta: events.NewMeta(c.TenantID, uuid.NewString(), now), PostID: uuid.NewString(), AttemptID: uuid.NewString(),
		ChannelID: events.ChannelID(c.TenantID, c.Platform, c.AccountID), Platform: c.Platform, AccountID: c.AccountID,
		Format: publishing.FormatText, Text: "hello", ExpiresAt: now.Add(time.Hour)}
	return publishFixture{t, s, &service.PublishService{Store: s, Platforms: registry, Sealer: sealer}, platform, intent}
}

func (f publishFixture) deliver() {
	f.t.Helper()
	payload, err := json.Marshal(f.intent)
	if err != nil {
		f.t.Fatal(err)
	}
	if err = f.service.Handle(context.Background(), payload); err != nil {
		f.t.Fatal(err)
	}
}

// run makes the job due and advances it one step.
func (f publishFixture) run() bool {
	f.t.Helper()
	f.due()
	found, err := f.service.RunOne(context.Background())
	if err != nil {
		f.t.Fatal(err)
	}
	return found
}

func (f publishFixture) due() {
	f.t.Helper()
	if _, err := f.store.Pool.Exec(context.Background(), "UPDATE connector.publish_jobs SET available_at=now() WHERE attempt_id=$1", f.intent.AttemptID); err != nil {
		f.t.Fatal(err)
	}
}

func (f publishFixture) reports() []publishing.PublishCompleted {
	f.t.Helper()
	rows, err := f.store.Pool.Query(context.Background(), "SELECT payload FROM connector.outbound_events WHERE topic=$1 AND event_key=$2 ORDER BY available_at", publishing.PublishCompletedTopic, f.intent.PostID)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	out := []publishing.PublishCompleted{}
	for rows.Next() {
		var payload []byte
		var e publishing.PublishCompleted
		if err = rows.Scan(&payload); err != nil || json.Unmarshal(payload, &e) != nil || e.Validate() != nil {
			f.t.Fatal("invalid report", err)
		}
		out = append(out, e)
	}
	return out
}

func (f publishFixture) only(status, category string, retry bool, commits int) {
	f.t.Helper()
	got := f.reports()
	if len(got) != 1 || got[0].Status != status || got[0].ErrorCategory != category || got[0].Retryable != retry || f.platform.Commits != commits {
		f.t.Fatalf("reports %+v, commits %d", got, f.platform.Commits)
	}
}

func TestPublishCommitsOnceAcrossRedelivery(t *testing.T) {
	f := newPublishFixture(t)
	f.deliver()
	f.deliver()
	if !f.run() {
		t.Fatal("no job")
	}
	f.deliver()
	if f.run() {
		t.Fatal("a finished job ran again")
	}
	f.only(publishing.StatusPublished, "", false, 1)
}

func TestPublishPreparesThenPolls(t *testing.T) {
	f := newPublishFixture(t)
	f.platform.async = true
	f.deliver()
	f.run() // preparing
	f.run() // commit, still processing
	f.run() // poll
	got := f.reports()
	if len(got) != 2 || got[0].Status != publishing.StatusProcessing || got[1].Status != publishing.StatusPublished || got[1].ExternalPostID != "post-1" || f.platform.Commits != 1 {
		t.Fatalf("%+v %d", got, f.platform.Commits)
	}
}

func TestPublishFailuresBeforeAndAtCommit(t *testing.T) {
	for name, c := range map[string]struct {
		prepare, commit error
		status          string
		category        string
		retry           bool
		commits         int
	}{
		"unanswered prepare": {prepare: &plugin.ProviderError{Category: publishing.ErrorTransport, Unknown: true}, status: publishing.StatusFailed, category: publishing.ErrorTransport, retry: true},
		"unanswered commit":  {commit: &plugin.ProviderError{Category: publishing.ErrorTransport, Unknown: true}, status: publishing.StatusUnknown, category: publishing.ErrorTransport, commits: 1},
		"unclassified":       {commit: errors.New("boom"), status: publishing.StatusUnknown, category: publishing.ErrorTransport, commits: 1},
		"rate limit":         {commit: &plugin.ProviderError{Category: publishing.ErrorRateLimit}, status: publishing.StatusFailed, category: publishing.ErrorRateLimit, retry: true, commits: 1},
		"permission":         {commit: &plugin.ProviderError{Category: publishing.ErrorPermissionMissing}, status: publishing.StatusFailed, category: publishing.ErrorPermissionMissing, commits: 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPublishFixture(t)
			f.platform.prepareErr, f.platform.commitErr = c.prepare, c.commit
			f.deliver()
			f.run()
			f.run()
			f.only(c.status, c.category, c.retry, c.commits)
		})
	}
}

func TestPublishCrashAtEachStage(t *testing.T) {
	ctx := context.Background()
	claim := func(f publishFixture) service.PublishJob {
		f.due()
		job, err := f.store.ClaimPublish(ctx)
		if err != nil || job == nil {
			t.Fatal("claim", err)
		}
		return *job
	}
	t.Run("before commit is published by the next worker", func(t *testing.T) {
		f := newPublishFixture(t)
		f.deliver()
		stale := claim(f)
		f.run()
		f.only(publishing.StatusPublished, "", false, 1)
		if err := f.store.SavePublish(ctx, stale, service.PublishUpdate{Stage: service.StageCommitting}); !errors.Is(err, service.ErrLeaseLost) {
			t.Fatal("a stale worker may not commit", err)
		}
	})
	t.Run("expired lease may not start a commit", func(t *testing.T) {
		f := newPublishFixture(t)
		f.deliver()
		job := claim(f)
		f.due()
		if err := f.store.SavePublish(ctx, job, service.PublishUpdate{Stage: service.StageCommitting}); !errors.Is(err, service.ErrLeaseLost) {
			t.Fatal(err)
		}
	})
	t.Run("during commit is unknown", func(t *testing.T) {
		f := newPublishFixture(t)
		f.deliver()
		if err := f.store.SavePublish(ctx, claim(f), service.PublishUpdate{Stage: service.StageCommitting, Wait: service.PublishLease}); err != nil {
			t.Fatal(err)
		}
		f.run()
		f.only(publishing.StatusUnknown, publishing.ErrorTransport, false, 0)
	})
}

func TestPublishProcessingEndsUnknownAfterTheLimit(t *testing.T) {
	f := newPublishFixture(t)
	f.platform.async = true
	f.platform.pollErr = &plugin.ProviderError{Category: publishing.ErrorAuthExpired}
	f.deliver()
	f.run()
	f.run()
	f.run() // a failing poll only delays
	if got := f.reports(); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
	f.service.Now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	f.run()
	if got := f.reports(); len(got) != 2 || got[1].Status != publishing.StatusUnknown || f.platform.Commits != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestPublishRefusesExpiredAndForeignChannels(t *testing.T) {
	for name, c := range map[string]struct {
		change   func(*publishing.PublishRequested)
		category string
	}{
		"expired":        {func(i *publishing.PublishRequested) { i.ExpiresAt = time.Now().Add(-time.Minute) }, publishing.ErrorExpired},
		"another tenant": {func(i *publishing.PublishRequested) { i.TenantID = uuid.NewString() }, publishing.ErrorChannelInactive},
		"another page":   {func(i *publishing.PublishRequested) { i.AccountID = "other" }, publishing.ErrorChannelInactive},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPublishFixture(t)
			c.change(&f.intent)
			f.deliver()
			f.run()
			f.only(publishing.StatusFailed, c.category, false, 0)
		})
	}
}

type photoURLs struct{ err error }

func (p photoURLs) SendURL(_ context.Context, _, id, kind string) (string, string, error) {
	return "https://r2.example/" + id + "?sig=x", "", p.err
}

func TestPublishResolvesPhotosOnlyWhenPublishing(t *testing.T) {
	for name, c := range map[string]struct {
		media    service.MediaURLs
		status   string
		category string
		retry    bool
		commits  int
	}{
		"ready":       {media: photoURLs{}, status: publishing.StatusPublished, commits: 1},
		"gone":        {media: photoURLs{err: &service.MediaUnavailableError{Code: service.MediaCodeNotFound}}, status: publishing.StatusFailed, category: publishing.ErrorInvalidContent},
		"unreachable": {media: photoURLs{err: errors.New("down")}, status: publishing.StatusFailed, category: publishing.ErrorTransport, retry: true},
		"disabled":    {status: publishing.StatusFailed, category: publishing.ErrorTransport},
	} {
		t.Run(name, func(t *testing.T) {
			f := newPublishFixture(t)
			f.service.Media = c.media
			f.intent.Format, f.intent.MediaIDs = publishing.FormatPhoto, []string{uuid.NewString()}
			f.deliver()
			f.run()
			f.only(c.status, c.category, c.retry, c.commits)
			var stored string
			if err := f.store.Pool.QueryRow(context.Background(), "SELECT convert_from(intent,'UTF8') || provider_state::text FROM connector.publish_jobs WHERE attempt_id=$1", f.intent.AttemptID).Scan(&stored); err != nil || strings.Contains(stored, "sig=") {
				t.Fatal("a photo URL was stored", err)
			}
		})
	}
}

func TestAnotherWorkerTakesOverMidPoll(t *testing.T) {
	ctx := context.Background()
	f := newPublishFixture(t)
	f.platform.async = true
	f.deliver()
	f.run() // preparing
	f.run() // committed, processing
	f.due()
	stale, err := f.store.ClaimPublish(ctx)
	if err != nil || stale == nil || stale.Stage != service.StageProcessing || stale.State["container"] != "c1" || stale.CommittedAt.IsZero() {
		t.Fatal(stale, err)
	}
	// The first worker stalls; a second one finishes from the stored state without committing again.
	f.run()
	if err := f.store.SavePublish(ctx, *stale, service.PublishUpdate{Stage: service.StageProcessing}); !errors.Is(err, service.ErrLeaseLost) {
		t.Fatal(err)
	}
	if got := f.reports(); len(got) != 2 || got[1].Status != publishing.StatusPublished || f.platform.Commits != 1 {
		t.Fatalf("%+v %d", got, f.platform.Commits)
	}
}

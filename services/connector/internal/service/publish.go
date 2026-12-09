package service

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

// Publish job stages.
const (
	StageQueued     = "queued"
	StagePreparing  = "preparing"
	StageCommitting = "committing"
	StageProcessing = "processing"
	StageDone       = "done"
)

const (
	// publishCallTimeout bounds one provider step, long enough for a platform to fetch a video; PublishLease must
	// outlast it.
	publishCallTimeout = 5 * time.Minute
	PublishLease       = 6 * time.Minute
	// publishProcessingLimit is how long after Commit an unfinished post is reported unknown.
	publishProcessingLimit = time.Hour
	minPublishWait         = 5 * time.Second
	maxPublishWait         = 5 * time.Minute
)

// PublishJob is one leased publication. Fence identifies the lease.
type PublishJob struct {
	Intent      publishing.PublishRequested
	Stage       string
	State       plugin.PublishState
	ExternalID  string
	CommittedAt time.Time
	Fence       int64
}

// PublishUpdate moves a job to Stage, available again after Wait. Report, when set, is enqueued in the same
// transaction.
type PublishUpdate struct {
	Stage      string
	State      plugin.PublishState
	ExternalID string
	Wait       time.Duration
	Report     *publishing.PublishCompleted
}

// PublishGrant is the sealed token of a channel; SealContext is the associated data it was sealed with.
type PublishGrant struct {
	Credential  Sealed
	SealContext string
}

// ErrLeaseLost means another worker owns the job now.
var ErrLeaseLost = errors.New("publish lease lost")

type PublishStore interface {
	// EnqueuePublish records the intent once per attempt_id.
	EnqueuePublish(ctx context.Context, intent publishing.PublishRequested, now time.Time) error
	// ClaimPublish leases one due job; nil when none is due.
	ClaimPublish(ctx context.Context) (*PublishJob, error)
	// PublishGrant returns the token of the intent's channel; nil when the channel has none.
	PublishGrant(ctx context.Context, intent publishing.PublishRequested) (*PublishGrant, error)
	// SavePublish applies an update under the job's fence. Entering StageCommitting also requires a live lease.
	SavePublish(ctx context.Context, job PublishJob, update PublishUpdate) error
}

// PublishService turns publish intents into jobs and runs them. Commit is called at most once per attempt.
type PublishService struct {
	Store     PublishStore
	Platforms *plugin.Registry
	Sealer    Sealer
	// Media resolves photo URLs when a post is published; nil (media disabled) fails posts with photos.
	Media MediaURLs
	Now   func() time.Time
}

func (s *PublishService) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Handle stores one intent. A returned error other than ErrInvalidIntent is a storage failure to retry.
func (s *PublishService) Handle(ctx context.Context, payload []byte) error {
	var intent publishing.PublishRequested
	if json.Unmarshal(payload, &intent) != nil || intent.Validate() != nil {
		return ErrInvalidIntent
	}
	return s.Store.EnqueuePublish(ctx, intent, s.now())
}

// RunOne advances one due job by one step, and reports whether there was one.
func (s *PublishService) RunOne(ctx context.Context) (bool, error) {
	job, err := s.Store.ClaimPublish(ctx)
	if err != nil || job == nil {
		return false, err
	}
	switch job.Stage {
	case StageCommitting:
		// The worker that was committing is gone: the post may exist, so it is never committed again.
		return true, s.finish(ctx, *job, publishing.StatusUnknown, publishing.ErrorTransport, "interrupted", false)
	case StageProcessing:
		return true, s.poll(ctx, *job)
	}
	return true, s.publish(ctx, *job)
}

// publisher resolves the platform and channel token. A non-empty code means the job cannot reach the provider; an
// error is a storage failure that leaves the job for a later lease.
func (s *PublishService) publisher(ctx context.Context, intent publishing.PublishRequested) (plugin.Publisher, plugin.PublishCredential, string, error) {
	none := plugin.PublishCredential{}
	p, err := s.Platforms.Publisher(intent.Platform)
	if err != nil {
		return nil, none, "platform_unavailable", nil
	}
	grant, err := s.Store.PublishGrant(ctx, intent)
	if err != nil {
		return nil, none, "", err
	}
	if grant == nil {
		return nil, none, "no_credential", nil
	}
	token, err := s.Sealer.Open(grant.Credential.Ciphertext, grant.Credential.KeyVersion, []byte(grant.SealContext))
	if err != nil {
		return nil, none, "credential_unreadable", nil
	}
	return p, plugin.PublishCredential{AccountID: intent.AccountID, Token: string(token)}, "", nil
}

func (s *PublishService) publish(ctx context.Context, job PublishJob) error {
	intent := job.Intent
	if !s.now().Before(intent.ExpiresAt) {
		return s.finish(ctx, job, publishing.StatusFailed, publishing.ErrorExpired, "", false)
	}
	p, credential, code, err := s.publisher(ctx, intent)
	if err != nil {
		return err
	}
	if code != "" {
		return s.finish(ctx, job, publishing.StatusFailed, publishing.ErrorChannelInactive, code, false)
	}
	draft := plugin.PublishDraft{Format: intent.Format, Text: intent.Text, LinkURL: intent.LinkURL}
	if len(intent.MediaIDs) > 0 && s.Media == nil {
		return s.finish(ctx, job, publishing.StatusFailed, publishing.ErrorTransport, MediaCodeDisabled, false)
	}
	kind := "image"
	if intent.Format == publishing.FormatVideo || intent.Format == publishing.FormatReel {
		kind = "video"
	}
	for _, id := range intent.MediaIDs {
		call, cancel := context.WithTimeout(ctx, OutboundMediaTimeout)
		url, _, err := s.Media.SendURL(call, intent.TenantID, id, kind)
		cancel()
		var unavailable *MediaUnavailableError
		switch {
		case errors.As(err, &unavailable):
			return s.finish(ctx, job, publishing.StatusFailed, publishing.ErrorInvalidContent, unavailable.Code, false)
		case err != nil && ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			// Nothing was sent: the API may try again.
			return s.finish(ctx, job, publishing.StatusFailed, publishing.ErrorTransport, MediaCodeTransport, true)
		}
		draft.Media = append(draft.Media, plugin.OutboundMedia{Kind: kind, URL: url})
	}
	if issues := p.Validate(draft); len(issues) > 0 {
		return s.finish(ctx, job, publishing.StatusFailed, publishing.ErrorInvalidContent, issues[0].Code, false)
	}
	call, cancel := context.WithTimeout(ctx, publishCallTimeout)
	state, wait, err := p.Prepare(call, credential, draft, job.State)
	cancel()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Nothing is public yet, so even an unanswered call is a definite failure.
		pe := providerError(err)
		return s.finish(ctx, job, publishing.StatusFailed, pe.Category, pe.Code, retryable(pe.Category))
	}
	job.State = state
	if wait > 0 {
		return s.Store.SavePublish(ctx, job, PublishUpdate{Stage: StagePreparing, State: state, Wait: boundWait(wait)})
	}
	// Recorded before the call: from here on a crash means unknown, never a second Commit.
	if err = s.Store.SavePublish(ctx, job, PublishUpdate{Stage: StageCommitting, State: state, Wait: PublishLease}); err != nil {
		return err
	}
	job.Stage = StageCommitting
	// Shutdown must not cut off a call that may already be creating the post.
	call, cancel = context.WithTimeout(context.WithoutCancel(ctx), publishCallTimeout)
	result, err := p.Commit(call, credential, draft, state)
	cancel()
	if err != nil {
		pe := providerError(err)
		if pe.Unknown {
			return s.finish(ctx, job, publishing.StatusUnknown, pe.Category, pe.Code, false)
		}
		return s.finish(ctx, job, publishing.StatusFailed, pe.Category, pe.Code, retryable(pe.Category))
	}
	if result.State != nil {
		job.State = result.State
	}
	job.ExternalID = result.ExternalID
	if result.Pending {
		save, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer stop()
		return s.Store.SavePublish(save, job, PublishUpdate{Stage: StageProcessing, State: job.State, ExternalID: job.ExternalID,
			Wait: boundWait(result.RetryAfter), Report: s.report(job, publishing.StatusProcessing, "", "", false)})
	}
	return s.published(ctx, job)
}

func (s *PublishService) poll(ctx context.Context, job PublishJob) error {
	p, credential, code, err := s.publisher(ctx, job.Intent)
	if err != nil {
		return err
	}
	if code != "" {
		return s.finish(ctx, job, publishing.StatusUnknown, publishing.ErrorChannelInactive, code, false)
	}
	call, cancel := context.WithTimeout(ctx, publishCallTimeout)
	result, err := p.Poll(call, credential, plugin.PublishResult{State: job.State, ExternalID: job.ExternalID, Pending: true})
	cancel()
	wait := 30 * time.Second
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Only a platform's refusal of the content proves there is no post; any other failure just delays the answer.
		if pe := providerError(err); pe.Category == publishing.ErrorInvalidContent && !pe.Unknown {
			return s.finish(ctx, job, publishing.StatusFailed, pe.Category, pe.Code, false)
		}
	} else {
		if result.State != nil {
			job.State = result.State
		}
		if result.ExternalID != "" {
			job.ExternalID = result.ExternalID
		}
		if !result.Pending {
			return s.published(ctx, job)
		}
		wait = boundWait(result.RetryAfter)
	}
	if !s.now().Before(job.CommittedAt.Add(publishProcessingLimit)) {
		return s.finish(ctx, job, publishing.StatusUnknown, publishing.ErrorTransport, "processing_timeout", false)
	}
	return s.Store.SavePublish(ctx, job, PublishUpdate{Stage: StageProcessing, State: job.State, ExternalID: job.ExternalID, Wait: wait})
}

func (s *PublishService) published(ctx context.Context, job PublishJob) error {
	if job.ExternalID == "" {
		return s.finish(ctx, job, publishing.StatusUnknown, publishing.ErrorTransport, "no_post_id", false)
	}
	return s.finish(ctx, job, publishing.StatusPublished, "", "", false)
}

func (s *PublishService) report(job PublishJob, status, category, code string, again bool) *publishing.PublishCompleted {
	return &publishing.PublishCompleted{Meta: events.NewMeta(job.Intent.TenantID, job.Intent.CorrelationID, s.now()), PostID: job.Intent.PostID,
		AttemptID: job.Intent.AttemptID, ChannelID: job.Intent.ChannelID, Status: status, ErrorCategory: category, ErrorCode: clip(code, 64),
		ExternalPostID: clip(job.ExternalID, 255), Retryable: again}
}

// finish records a final outcome with a fresh context, so a shutdown after a provider call still saves it.
func (s *PublishService) finish(ctx context.Context, job PublishJob, status, category, code string, again bool) error {
	save, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	return s.Store.SavePublish(save, job, PublishUpdate{Stage: StageDone, State: job.State, ExternalID: job.ExternalID,
		Report: s.report(job, status, category, code, again)})
}

// providerError treats an unclassified failure as possibly delivered.
func providerError(err error) *plugin.ProviderError {
	var pe *plugin.ProviderError
	if errors.As(err, &pe) && pe.Category != "" {
		return pe
	}
	return &plugin.ProviderError{Category: publishing.ErrorTransport, Code: "unclassified", Unknown: true}
}

// retryable categories can succeed unchanged later; the others need a person.
func retryable(category string) bool {
	return category == publishing.ErrorRateLimit || category == publishing.ErrorTransport
}

func boundWait(d time.Duration) time.Duration { return min(max(d, minPublishWait), maxPublishWait) }

func clip(s string, n int) string { return s[:min(len(s), n)] }

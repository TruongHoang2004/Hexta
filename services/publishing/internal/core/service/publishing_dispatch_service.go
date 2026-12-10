package service

import (
	"context"
	"slices"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository"
	"github.com/google/uuid"
)

const publishingReapBatch = 100

// PublishingDispatchService is the only path from scheduled to publishing, and applies what the connector reports.
// Everything is decided on current state in the transaction that records it.
type PublishingDispatchService struct {
	store   repository.PublishingDispatchStore
	enabled bool
	now     func() time.Time
	// media releases the pins of finished posts; nil leaves them.
	media PublishingMedia
}

// WithMedia lets the worker release photos no unfinished post needs.
func (s *PublishingDispatchService) WithMedia(media PublishingMedia) *PublishingDispatchService {
	s.media = media
	return s
}

func NewPublishingDispatchService(store repository.PublishingDispatchStore, settings ChannelSettings) *PublishingDispatchService {
	return &PublishingDispatchService{store: store, enabled: settings.PublishingEnabled, now: func() time.Time { return time.Now().UTC() }}
}

// DispatchOne handles the earliest due post, and reports whether there was one.
func (s *PublishingDispatchService) DispatchOne(ctx context.Context) (bool, *apperrors.Error) {
	if !s.enabled {
		return false, nil
	}
	found := false
	err := s.store.WithinDispatch(ctx, func(r repository.PublishingDispatchStore) *apperrors.Error {
		now := s.now().Truncate(time.Microsecond)
		post, err := r.NextDue(ctx, now)
		if err != nil || post == nil {
			return err
		}
		found = true
		if err := s.dispatch(ctx, r, post, now); err != nil {
			return err
		}
		post.UpdatedAt = now
		return r.SavePost(ctx, *post)
	})
	return found && err == nil, err
}

// dispatch decides what becomes of a due post: sent, failed or returned to approval.
func (s *PublishingDispatchService) dispatch(ctx context.Context, r repository.PublishingDispatchStore, post *types.Post, now time.Time) *apperrors.Error {
	due := post.DueAt()
	if now.Sub(due) > types.PostMissedAfter {
		post.Block(publishing.ErrorExpired, "missed_schedule")
		return nil
	}
	target, err := r.Target(ctx, post.TenantID, post.ChannelID)
	if err != nil {
		return err
	}
	scopes := types.ChannelPlatforms[target.Platform].PublishingScopes
	switch {
	case !target.TenantActive:
		post.Block(publishing.ErrorChannelInactive, "tenant_inactive")
		return nil
	case target.Connection == "" || len(scopes) == 0:
		post.Block(publishing.ErrorChannelInactive, "disconnected")
		return nil
	// A paused channel only pauses messaging; a dead authorization stops both.
	case target.Connection == types.ChannelStatusAuthExpired:
		post.Block(publishing.ErrorAuthExpired, "")
		return nil
	case slices.ContainsFunc(scopes, func(scope string) bool { return !slices.Contains(target.Scopes, scope) }):
		post.Block(publishing.ErrorPermissionMissing, "")
		return nil
	}
	allowed, err := mayPublish(ctx, r, *post)
	if err != nil {
		return err
	}
	if !allowed {
		post.Hold()
		return nil
	}
	intent := publishing.PublishRequested{Meta: events.NewMeta(post.TenantID, post.ID, now), PostID: post.ID, AttemptID: uuid.NewString(),
		ChannelID: post.ChannelID, Platform: target.Platform, AccountID: target.AccountID, Format: publishing.FormatText, Text: post.Content,
		ExpiresAt: due.Add(types.PostMissedAfter).UTC()}
	switch {
	case post.MediaKind == "video" && post.Reel:
		intent.Format, intent.MediaIDs = publishing.FormatReel, post.MediaIDs
	case post.MediaKind == "video":
		intent.Format, intent.MediaIDs = publishing.FormatVideo, post.MediaIDs
	case len(post.MediaIDs) == 1:
		intent.Format, intent.MediaIDs = publishing.FormatPhoto, post.MediaIDs
	case len(post.MediaIDs) > 1:
		intent.Format, intent.MediaIDs = publishing.FormatAlbum, post.MediaIDs
	case post.LinkURL != "":
		intent.Format, intent.LinkURL = publishing.FormatLink, post.LinkURL
	}
	// A post that cannot be sent must not stay at the head of the queue.
	if intent.Validate() != nil {
		post.Block(publishing.ErrorInvalidContent, "invalid_request")
		return nil
	}
	if err := r.InsertAttempt(ctx, types.PostAttempt{ID: intent.AttemptID, TenantID: post.TenantID, PostID: post.ID, Status: types.AttemptSent,
		ExpiresAt: intent.ExpiresAt, CreatedAt: now}); err != nil {
		return err
	}
	post.Dispatch(intent.AttemptID)
	return r.EnqueuePublish(ctx, intent)
}

// mayPublish: the current content is approved, or whoever scheduled it may still publish here without approval.
func mayPublish(ctx context.Context, r repository.PublishingDispatchStore, post types.Post) (bool, *apperrors.Error) {
	if post.ApprovedRevision == post.ContentRevision {
		return true, nil
	}
	_, member, admin, err := r.PublishingScope(ctx, post.TenantID, post.ScheduledBy)
	if err != nil || !member {
		return false, err
	}
	groups, err := r.Groups(ctx, post.TenantID)
	if err != nil {
		return false, err
	}
	access := types.ResolvePublishingAccess(admin, post.ScheduledBy, []types.PublishingChannel{{ID: post.ChannelID}}, groups)
	return len(access) == 1 && access[0].CanPublishDirectly(), nil
}

// ReleasePhotos unpins photos no unfinished post uses, returning them to the media retention period. A post that
// takes one up meanwhile gets it pinned again.
func (s *PublishingDispatchService) ReleasePhotos(ctx context.Context) *apperrors.Error {
	if s.media == nil {
		return nil
	}
	idle, err := s.store.IdlePins(ctx, s.now().Add(-publishingPinGrace), publishingReapBatch)
	if err != nil {
		return err
	}
	tenants := map[string][]string{}
	for _, u := range idle {
		tenants[u.TenantID] = append(tenants[u.TenantID], u.MediaID)
	}
	for tenant, ids := range tenants {
		if _, err := s.media.SetPinned(ctx, tenant, ids, false); err != nil {
			return mediaUnavailable(ctx)
		}
		used, err := s.store.UsedMedia(ctx, tenant, ids)
		if err != nil {
			return err
		}
		released, again := []string{}, []string{}
		for _, id := range ids {
			if used[id] {
				again = append(again, id)
			} else {
				released = append(released, id)
			}
		}
		if len(again) > 0 {
			if _, err := s.media.SetPinned(ctx, tenant, again, true); err != nil {
				return mediaUnavailable(ctx)
			}
		}
		if err := s.store.SetUploadPinned(ctx, tenant, released, false); err != nil {
			return err
		}
	}
	return nil
}

// ConsumeResult applies one connector report. Reports for unknown or superseded attempts change nothing.
func (s *PublishingDispatchService) ConsumeResult(ctx context.Context, e publishing.PublishCompleted) *apperrors.Error {
	return s.apply(ctx, e.TenantID, e.PostID, e.AttemptID, types.PublishOutcome{Status: e.Status, ExternalPostID: e.ExternalPostID,
		ErrorCategory: e.ErrorCategory, ErrorCode: e.ErrorCode, Retryable: e.Retryable, RetryAfter: time.Duration(e.RetryAfterSeconds) * time.Second})
}

// ReapOverdue marks attempts that never got an answer as unknown, for a person to check.
func (s *PublishingDispatchService) ReapOverdue(ctx context.Context) *apperrors.Error {
	overdue, err := s.store.OverdueAttempts(ctx, s.now().Add(-types.PostResultGrace), publishingReapBatch)
	if err != nil {
		return err
	}
	for _, a := range overdue {
		if err := s.apply(ctx, a.TenantID, a.PostID, a.ID, types.PublishOutcome{Status: types.AttemptUnknown,
			ErrorCategory: publishing.ErrorTransport, ErrorCode: "no_result"}); err != nil {
			return err
		}
	}
	return nil
}

func (s *PublishingDispatchService) apply(ctx context.Context, tenant, postID, attemptID string, o types.PublishOutcome) *apperrors.Error {
	return s.store.WithinDispatch(ctx, func(r repository.PublishingDispatchStore) *apperrors.Error {
		post, err := r.Post(ctx, tenant, postID, true)
		if err != nil {
			if err.HTTPStatus == 404 {
				return nil
			}
			return err
		}
		a, err := r.Attempt(ctx, tenant, attemptID)
		if err != nil || a == nil || a.PostID != post.ID {
			return err
		}
		now := s.now().Truncate(time.Microsecond)
		// The attempt keeps its first final answer; unknown may still be settled by a late one.
		final := a.Status == types.AttemptPublished || a.Status == types.AttemptFailed
		if final || (o.Status == types.AttemptProcessing && a.Status != types.AttemptSent) {
			return nil
		}
		a.Status, a.ErrorCategory, a.ErrorCode, a.ExternalPostID = o.Status, o.ErrorCategory, o.ErrorCode, o.ExternalPostID
		if o.Status != types.AttemptProcessing {
			a.CompletedAt = &now
		}
		if err := r.SaveAttempt(ctx, *a); err != nil {
			return err
		}
		if post.AttemptID != a.ID || !post.Apply(o, now) {
			return nil
		}
		post.UpdatedAt = now
		if err := r.SavePost(ctx, *post); err != nil {
			return err
		}
		if post.Status != types.PostPublished || post.LibraryItemID == "" {
			return nil
		}
		return r.RecordLibraryPublish(ctx, tenant, post.LibraryItemID, post.ArchiveItem, now)
	})
}

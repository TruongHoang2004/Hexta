package service

import (
	"context"
	stderrors "errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository"
	"github.com/google/uuid"
)

// PublishingPostService authors, schedules and approves posts. Nothing here publishes: a scheduled post waits for the
// dispatcher. What a person may do comes from types.ResolvePublishingAccess, read in the same transaction.
type PublishingPostService struct {
	store   repository.PublishingPostStore
	enabled bool
	now     func() time.Time
	// media is nil without a media service: posts then cannot carry photos.
	media PublishingMedia
	// captions is nil without an AI service.
	captions CaptionWriter
}

func NewPublishingPostService(store repository.PublishingPostStore, settings ChannelSettings) *PublishingPostService {
	return &PublishingPostService{store: store, enabled: settings.PublishingEnabled, now: func() time.Time { return time.Now().UTC() }}
}

// NewPost is one create request; each channel gets its own post.
type NewPost struct {
	ChannelIDs                                []string
	Content, LinkURL, Intent, ClientRequestID string
	ScheduledAt                               *time.Time
	PublishNow                                bool
	MediaIDs                                  []string
	Reel                                      bool
	// LibraryItemID is the item the content was copied from; ArchiveItem archives it once a copy is published.
	LibraryItemID string
	ArchiveItem   bool
}

// PostVersion names a post as the caller last saw it.
type PostVersion struct {
	ID      string
	Version int64
}

func (s *PublishingPostService) within(ctx context.Context, tenant, actor string, fn func(repository.PublishingPostStore, map[string]types.ChannelAccess) *apperrors.Error) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	return s.store.WithinPosts(ctx, func(r repository.PublishingPostStore) *apperrors.Error {
		active, member, admin, err := r.PublishingScope(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if !active || !member {
			return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
		}
		access := map[string]types.ChannelAccess{}
		if s.enabled {
			groups, err := r.Groups(ctx, tenant)
			if err != nil {
				return err
			}
			channels, err := r.Channels(ctx, tenant, publishingPlatforms())
			if err != nil {
				return err
			}
			for _, a := range types.ResolvePublishingAccess(admin, actor, channels, groups) {
				access[a.ID] = a
			}
		}
		return fn(r, access)
	})
}

func postError(ctx context.Context, err error) *apperrors.Error {
	if stderrors.Is(err, types.ErrPostForbidden) {
		return apperrors.ErrForbidden(ctx).SetDetail(err.Error())
	}
	return apperrors.ErrConflict(ctx, "post", err.Error())
}

func (s *PublishingPostService) due(ctx context.Context, at *time.Time) (*time.Time, *apperrors.Error) {
	if at == nil {
		return nil, nil
	}
	utc := at.UTC().Truncate(time.Microsecond)
	if utc.After(s.now().Add(types.PostMaxAhead)) {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("a post can be scheduled at most one year ahead")
	}
	return &utc, nil
}

func checkContent(ctx context.Context, content, link string, media []string) *apperrors.Error {
	if !types.ValidPostContent(content, link, media) {
		return apperrors.ErrBadRequest(ctx).SetDetail("a post needs text (at most 63206 characters), an http(s) link, or 1–10 photos without a link")
	}
	return nil
}

// List returns posts on channels the actor can see, latest scheduled first.
func (s *PublishingPostService) List(ctx context.Context, tenant, actor string, channel, status string, from, to *time.Time) ([]types.Post, *apperrors.Error) {
	result := []types.Post{}
	err := s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		visible := []string{}
		for id := range access {
			if channel == "" || channel == id {
				visible = append(visible, id)
			}
		}
		var err *apperrors.Error
		result, err = r.Posts(ctx, tenant, repository.PostFilter{Channels: visible, Status: status, From: from, To: to})
		return err
	})
	return result, err
}

// Get returns one post; a post on a channel the actor cannot see reads as missing.
func (s *PublishingPostService) Get(ctx context.Context, tenant, actor, id string) (*types.Post, *apperrors.Error) {
	var result *types.Post
	err := s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		var err *apperrors.Error
		result, _, err = visiblePost(ctx, r, access, tenant, id, false)
		return err
	})
	return result, err
}

func visiblePost(ctx context.Context, r repository.PublishingPostStore, access map[string]types.ChannelAccess, tenant, id string, lock bool) (*types.Post, types.ChannelAccess, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, types.ChannelAccess{}, apperrors.ErrBadRequest(ctx).SetDetail("invalid post ID")
	}
	post, err := r.Post(ctx, tenant, id, lock)
	if err != nil {
		return nil, types.ChannelAccess{}, err
	}
	a, ok := access[post.ChannelID]
	if !ok {
		return nil, types.ChannelAccess{}, apperrors.ErrNotFound(ctx, "post", "not found")
	}
	return post, a, nil
}

// Create makes one post per channel, all or none. Repeating a request key returns what it made the first time.
func (s *PublishingPostService) Create(ctx context.Context, tenant, actor string, input NewPost) ([]types.Post, *apperrors.Error) {
	input.LinkURL = strings.TrimSpace(input.LinkURL)
	if err := checkContent(ctx, input.Content, input.LinkURL, input.MediaIDs); err != nil {
		return nil, err
	}
	channels := slices.Clone(input.ChannelIDs)
	slices.Sort(channels)
	channels = slices.Compact(channels)
	if len(channels) == 0 || len(channels) > types.PostMaxChannels {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("choose 1-50 channels")
	}
	if _, err := uuid.Parse(input.ClientRequestID); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("client_request_id must be a UUID")
	}
	at, appErr := s.due(ctx, input.ScheduledAt)
	if appErr != nil {
		return nil, appErr
	}
	now := s.now().Truncate(time.Microsecond)
	if input.PublishNow {
		at = &now
	}
	if input.Intent != types.PostIntentDraft && at == nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("scheduled_at or publish_now is required")
	}
	kind, mediaErr := s.holdMedia(ctx, tenant, actor, mediaHolder{item: input.LibraryItemID}, input.MediaIDs, input.Reel)
	if mediaErr != nil {
		return nil, mediaErr
	}
	var result []types.Post
	err := s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		existing, err := r.Requested(ctx, tenant, actor, input.ClientRequestID)
		if err != nil {
			return err
		}
		if len(existing) > 0 {
			same := len(existing) == len(channels)
			for i := 0; same && i < len(existing); i++ {
				same = existing[i].ChannelID == channels[i] && access[existing[i].ChannelID].Role != ""
			}
			if !same {
				return apperrors.ErrConflict(ctx, "post", "client_request_id was already used for another request")
			}
			result = existing
			return nil
		}
		if input.LibraryItemID == "" && input.ArchiveItem {
			return apperrors.ErrBadRequest(ctx).SetDetail("only a library item can be archived after publishing")
		}
		if input.LibraryItemID != "" {
			item, err := visibleItem(ctx, r, access, tenant, input.LibraryItemID, false)
			if err != nil {
				return err
			}
			if item.ArchivedAt != nil {
				return apperrors.ErrConflict(ctx, "library item", "is archived; restore it first")
			}
			// Archiving hides the item from everyone, so it needs the right to edit it.
			if input.ArchiveItem && !types.LibraryAuthor(item.ChannelID, access) {
				return apperrors.ErrForbidden(ctx).SetDetail("you cannot archive this library item")
			}
		}
		batch := ""
		if len(channels) > 1 {
			batch = uuid.NewString()
		}
		for _, channel := range channels {
			a, ok := access[channel]
			if !ok {
				return apperrors.ErrForbidden(ctx).SetDetail("you cannot post to one of these channels")
			}
			post := types.Post{ID: uuid.NewString(), TenantID: tenant, ChannelID: channel, BatchID: batch, ClientRequestID: input.ClientRequestID,
				Content: input.Content, LinkURL: input.LinkURL, MediaIDs: input.MediaIDs, MediaKind: kind, Reel: input.Reel, LibraryItemID: input.LibraryItemID, ArchiveItem: input.ArchiveItem, ScheduledAt: at, CreatedBy: actor, CreatedAt: now, UpdatedAt: now}
			if err := post.Start(input.Intent, a, actor, now); err != nil {
				return postError(ctx, err)
			}
			if err := r.InsertPost(ctx, post); err != nil {
				return err
			}
			if err := r.Audit(ctx, tenant, actor, "post.created", "post", post.ID, map[string]any{"status": post.Status, "channel_id": channel}); err != nil {
				return err
			}
			result = append(result, post)
		}
		return r.SetUploadPinned(ctx, tenant, input.MediaIDs, true)
	})
	return result, err
}

// change applies one transition to a post at the version the caller saw.
func (s *PublishingPostService) change(ctx context.Context, tenant, actor, action string, target PostVersion, apply func(*types.Post, types.ChannelAccess, time.Time) error) (*types.Post, *apperrors.Error) {
	var result *types.Post
	err := s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		var err *apperrors.Error
		result, err = transition(ctx, r, access, tenant, actor, action, target, s.now().Truncate(time.Microsecond), apply)
		return err
	})
	return result, err
}

func transition(ctx context.Context, r repository.PublishingPostStore, access map[string]types.ChannelAccess, tenant, actor, action string, target PostVersion, now time.Time,
	apply func(*types.Post, types.ChannelAccess, time.Time) error) (*types.Post, *apperrors.Error) {
	post, a, err := visiblePost(ctx, r, access, tenant, target.ID, true)
	if err != nil {
		return nil, err
	}
	if post.Version != target.Version {
		return nil, apperrors.ErrConflict(ctx, "post", "changed; refresh before retrying")
	}
	if err := apply(post, a, now); err != nil {
		return nil, postError(ctx, err)
	}
	post.UpdatedAt = now
	if err := r.SavePost(ctx, *post); err != nil {
		return nil, err
	}
	return post, r.Audit(ctx, tenant, actor, action, "post", post.ID, map[string]any{"status": post.Status, "version": post.Version})
}

// Edit changes a post's content or time.
func (s *PublishingPostService) Edit(ctx context.Context, tenant, actor string, target PostVersion, content, link string, media []string, reel bool, at *time.Time) (*types.Post, *apperrors.Error) {
	link = strings.TrimSpace(link)
	if err := checkContent(ctx, content, link, media); err != nil {
		return nil, err
	}
	due, err := s.due(ctx, at)
	if err != nil {
		return nil, err
	}
	kind, mediaErr := s.holdMedia(ctx, tenant, actor, mediaHolder{post: target.ID}, media, reel)
	if mediaErr != nil {
		return nil, mediaErr
	}
	var result *types.Post
	err = s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		var err *apperrors.Error
		result, err = transition(ctx, r, access, tenant, actor, "post.edited", target, s.now().Truncate(time.Microsecond), func(p *types.Post, a types.ChannelAccess, now time.Time) error {
			return p.Edit(content, link, media, kind, reel, due, a, actor, now)
		})
		if err != nil {
			return err
		}
		if err := r.SetPostMedia(ctx, tenant, target.ID, media); err != nil {
			return err
		}
		return r.SetUploadPinned(ctx, tenant, media, true)
	})
	return result, err
}

// Submit sends a draft or rejected post towards publication.
func (s *PublishingPostService) Submit(ctx context.Context, tenant, actor string, target PostVersion) (*types.Post, *apperrors.Error) {
	return s.change(ctx, tenant, actor, "post.submitted", target, func(p *types.Post, a types.ChannelAccess, now time.Time) error {
		return p.Submit(a, actor, now)
	})
}

// Cancel withdraws a post.
func (s *PublishingPostService) Cancel(ctx context.Context, tenant, actor string, target PostVersion) (*types.Post, *apperrors.Error) {
	return s.change(ctx, tenant, actor, "post.cancelled", target, func(p *types.Post, a types.ChannelAccess, _ time.Time) error {
		return p.Cancel(a)
	})
}

// PublishNow makes a post due immediately; it is also how a person retries a failed one.
func (s *PublishingPostService) PublishNow(ctx context.Context, tenant, actor string, target PostVersion) (*types.Post, *apperrors.Error) {
	return s.change(ctx, tenant, actor, "post.publish_now", target, func(p *types.Post, a types.ChannelAccess, now time.Time) error {
		return p.PublishNow(a, actor, now)
	})
}

// Resolve records what a person found on the platform for an unknown outcome.
func (s *PublishingPostService) Resolve(ctx context.Context, tenant, actor string, target PostVersion, published bool, externalID string) (*types.Post, *apperrors.Error) {
	externalID = strings.TrimSpace(externalID)
	var result *types.Post
	err := s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		now := s.now().Truncate(time.Microsecond)
		var err *apperrors.Error
		result, err = transition(ctx, r, access, tenant, actor, "post.resolved", target, now, func(p *types.Post, a types.ChannelAccess, _ time.Time) error {
			return p.Resolve(published, externalID, a)
		})
		if err != nil || !published || result.LibraryItemID == "" {
			return err
		}
		return r.RecordLibraryPublish(ctx, tenant, result.LibraryItemID, result.ArchiveItem, now)
	})
	return result, err
}

// Review approves or rejects waiting posts, all or none.
func (s *PublishingPostService) Review(ctx context.Context, tenant, actor string, targets []PostVersion, approve bool, note string) ([]types.Post, *apperrors.Error) {
	note = strings.TrimSpace(note)
	if !utf8.ValidString(note) || utf8.RuneCountInString(note) > types.PostMaxNote {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("note must be at most 1000 characters")
	}
	// A stable lock order keeps two overlapping reviews from deadlocking.
	targets = slices.Clone(targets)
	slices.SortFunc(targets, func(a, b PostVersion) int { return strings.Compare(a.ID, b.ID) })
	if len(targets) == 0 || len(targets) > types.PostMaxList || len(slices.CompactFunc(slices.Clone(targets), func(a, b PostVersion) bool { return a.ID == b.ID })) != len(targets) {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("choose 1-500 different posts")
	}
	decision := "rejected"
	if approve {
		decision = "approved"
	}
	var result []types.Post
	err := s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		now := s.now().Truncate(time.Microsecond)
		for _, target := range targets {
			post, err := transition(ctx, r, access, tenant, actor, "post."+decision, target, now, func(p *types.Post, a types.ChannelAccess, now time.Time) error {
				return p.Review(approve, note, a, actor, now)
			})
			if err != nil {
				return err
			}
			if err := r.InsertReview(ctx, types.PostReview{ID: uuid.NewString(), TenantID: tenant, PostID: post.ID, ReviewerID: actor, Decision: decision, Note: note, Revision: post.ContentRevision, CreatedAt: now}); err != nil {
				return err
			}
			result = append(result, *post)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

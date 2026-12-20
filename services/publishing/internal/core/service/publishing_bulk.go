package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository"
	"github.com/google/uuid"
)

// BulkItem is one piece of content. Without ScheduledAt it takes the next time of the plan.
type BulkItem struct {
	Content, LinkURL, LibraryItemID string
	MediaIDs                        []string
	Reel                            bool
	ScheduledAt                     *time.Time
}

// BulkRequest makes every item a post on every channel.
type BulkRequest struct {
	ChannelIDs              []string
	Items                   []BulkItem
	Plan                    *types.SchedulePlan
	Intent, ClientRequestID string
}

// checkBulk validates the request and returns its channels sorted and unique.
func (s *PublishingPostService) checkBulk(ctx context.Context, input *BulkRequest) ([]string, *apperrors.Error) {
	channels := slices.Clone(input.ChannelIDs)
	slices.Sort(channels)
	channels = slices.Compact(channels)
	bad := func(detail string) *apperrors.Error { return apperrors.ErrBadRequest(ctx).SetDetail(detail) }
	switch {
	case len(channels) == 0 || len(channels) > types.PostMaxChannels:
		return nil, bad("choose 1-50 channels")
	case len(input.Items) == 0 || len(input.Items) > types.BulkMaxItems:
		return nil, bad("give 1-100 items")
	case len(input.Items)*len(channels) > types.BulkMaxPosts:
		return nil, bad("one request makes at most 500 posts")
	case input.Intent != types.PostIntentSchedule && input.Intent != types.PostIntentDraft:
		return nil, bad("intent must be schedule or draft")
	}
	for i := range input.Items {
		item := &input.Items[i]
		item.LinkURL = strings.TrimSpace(item.LinkURL)
		if !types.ValidPostContent(item.Content, item.LinkURL, item.MediaIDs) {
			return nil, bad(fmt.Sprintf("item %d needs text, a link, or photos without a link", i+1))
		}
		if item.ScheduledAt == nil {
			if input.Plan == nil {
				return nil, bad(fmt.Sprintf("item %d needs a time or a schedule plan", i+1))
			}
			continue
		}
		at, err := s.due(ctx, item.ScheduledAt)
		if err != nil {
			return nil, err
		}
		item.ScheduledAt = at
	}
	return channels, nil
}

// plan gives every item its time. Items without one share the plan's slots, in order.
func plan(ctx context.Context, r repository.PublishingPostStore, tenant string, channels []string, input BulkRequest, now time.Time) ([]types.PlannedTime, *apperrors.Error) {
	result := make([]types.PlannedTime, len(input.Items))
	open := []int{}
	for i, item := range input.Items {
		if item.ScheduledAt == nil {
			open = append(open, i)
			continue
		}
		result[i] = types.PlannedTime{At: *item.ScheduledAt, Explicit: true}
		if item.ScheduledAt.Before(now) {
			result[i] = types.PlannedTime{At: now, Explicit: true, Note: types.PlanNotePast}
		}
	}
	if len(open) == 0 {
		return result, nil
	}
	taken := types.Occupancy{}
	if input.Plan.AvoidConflicts {
		var err *apperrors.Error
		if taken, err = r.TakenTimes(ctx, tenant, channels, now.Add(-input.Plan.Gap()), now.Add(types.PostMaxAhead)); err != nil {
			return nil, err
		}
		// Fixed times of this request are taken too.
		for _, p := range result {
			if p.Explicit {
				for _, channel := range channels {
					taken[channel] = append(taken[channel], p.At)
				}
			}
		}
	}
	slots, planErr := input.Plan.Slots(len(open), now, channels, taken)
	if planErr != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail(planErr.Error())
	}
	for i, index := range open {
		result[index] = slots[i]
	}
	return result, nil
}

// requireChannels: the actor may write on every target.
func requireChannels(ctx context.Context, channels []string, access map[string]types.ChannelAccess) *apperrors.Error {
	for _, channel := range channels {
		if !access[channel].CanCreate() {
			return apperrors.ErrForbidden(ctx).SetDetail("you cannot post to one of these channels")
		}
	}
	return nil
}

// PreviewBulk shows when each item would go out, without saving anything.
func (s *PublishingPostService) PreviewBulk(ctx context.Context, tenant, actor string, input BulkRequest) ([]types.PlannedTime, *apperrors.Error) {
	channels, appErr := s.checkBulk(ctx, &input)
	if appErr != nil {
		return nil, appErr
	}
	var result []types.PlannedTime
	err := s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		if err := requireChannels(ctx, channels, access); err != nil {
			return err
		}
		var err *apperrors.Error
		result, err = plan(ctx, r, tenant, channels, input, s.now().Truncate(time.Microsecond))
		return err
	})
	return result, err
}

// CreateBulk saves all posts or none. Repeating a request key returns what it made the first time.
func (s *PublishingPostService) CreateBulk(ctx context.Context, tenant, actor string, input BulkRequest) ([]types.Post, *apperrors.Error) {
	channels, appErr := s.checkBulk(ctx, &input)
	if appErr != nil {
		return nil, appErr
	}
	if _, err := uuid.Parse(input.ClientRequestID); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("client_request_id must be a UUID")
	}
	kinds := make([]string, len(input.Items))
	media := []string{}
	for i, item := range input.Items {
		kind, err := s.holdMedia(ctx, tenant, actor, mediaHolder{item: item.LibraryItemID}, item.MediaIDs, item.Reel)
		if err != nil {
			return nil, err
		}
		kinds[i] = kind
		media = append(media, item.MediaIDs...)
	}
	var result []types.Post
	err := s.within(ctx, tenant, actor, func(r repository.PublishingPostStore, access map[string]types.ChannelAccess) *apperrors.Error {
		existing, err := r.Requested(ctx, tenant, actor, input.ClientRequestID)
		if err != nil {
			return err
		}
		if len(existing) > 0 {
			if len(existing) != len(channels)*len(input.Items) {
				return apperrors.ErrConflict(ctx, "post", "client_request_id was already used for another request")
			}
			result = existing
			return nil
		}
		if err := requireChannels(ctx, channels, access); err != nil {
			return err
		}
		now := s.now().Truncate(time.Microsecond)
		times, err := plan(ctx, r, tenant, channels, input, now)
		if err != nil {
			return err
		}
		batch := uuid.NewString()
		for i, item := range input.Items {
			if item.LibraryItemID != "" {
				source, err := visibleItem(ctx, r, access, tenant, item.LibraryItemID, false)
				if err != nil {
					return err
				}
				if source.ArchivedAt != nil {
					return apperrors.ErrConflict(ctx, "library item", "is archived; restore it first")
				}
			}
			at := times[i].At.Truncate(time.Microsecond)
			for _, channel := range channels {
				post := types.Post{ID: uuid.NewString(), TenantID: tenant, ChannelID: channel, BatchID: batch, ClientRequestID: input.ClientRequestID,
					Content: item.Content, LinkURL: item.LinkURL, MediaIDs: item.MediaIDs, MediaKind: kinds[i], Reel: item.Reel,
					LibraryItemID: item.LibraryItemID, BulkIndex: i, ScheduledAt: &at, CreatedBy: actor, CreatedAt: now, UpdatedAt: now}
				if err := post.Start(input.Intent, access[channel], actor, now); err != nil {
					return postError(ctx, err)
				}
				if err := r.InsertPost(ctx, post); err != nil {
					return err
				}
				result = append(result, post)
			}
		}
		if err := r.SetUploadPinned(ctx, tenant, media, true); err != nil {
			return err
		}
		return r.Audit(ctx, tenant, actor, "post.bulk_created", "post_batch", batch, map[string]any{"posts": len(result), "channels": len(channels)})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

package service

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository"
	"github.com/google/uuid"
)

// PublishingGroupService owns channel groups and answers who may publish where. The tenant owner and admins manage
// groups; every member can read their own access. Everything is refused while publishing is off.
type PublishingGroupService struct {
	store   repository.PublishingGroupStore
	enabled bool
	now     func() time.Time
}

func NewPublishingGroupService(store repository.PublishingGroupStore, settings ChannelSettings) *PublishingGroupService {
	return &PublishingGroupService{store: store, enabled: settings.PublishingEnabled, now: func() time.Time { return time.Now().UTC() }}
}

// publishingPlatforms are the channel types that can be posted to.
func publishingPlatforms() []string {
	result := []string{}
	for _, t := range types.ChannelTypes() {
		if len(t.PublishingScopes) > 0 {
			result = append(result, t.Type)
		}
	}
	return result
}

func (s *PublishingGroupService) within(ctx context.Context, tenant, actor string, fn func(repository.PublishingGroupStore, bool) *apperrors.Error) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	return s.store.WithinPublishing(ctx, func(r repository.PublishingGroupStore) *apperrors.Error {
		active, member, admin, err := r.PublishingScope(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if !active || !member {
			return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
		}
		return fn(r, admin)
	})
}

// manage runs fn for an administrator, with group changes serialized per tenant.
func (s *PublishingGroupService) manage(ctx context.Context, tenant, actor string, fn func(repository.PublishingGroupStore) *apperrors.Error) *apperrors.Error {
	return s.within(ctx, tenant, actor, func(r repository.PublishingGroupStore, admin bool) *apperrors.Error {
		if !s.enabled || !admin {
			return apperrors.ErrForbidden(ctx).SetDetail("only a tenant owner or admin can change channel groups while publishing is on")
		}
		if err := r.LockGroups(ctx, tenant); err != nil {
			return err
		}
		return fn(r)
	})
}

// Groups returns the groups and channels an administrator manages; anyone else gets nothing to manage.
func (s *PublishingGroupService) Groups(ctx context.Context, tenant, actor string) (bool, []types.PublishingGroup, []types.PublishingChannel, *apperrors.Error) {
	manageable, groups, channels := false, []types.PublishingGroup{}, []types.PublishingChannel{}
	err := s.within(ctx, tenant, actor, func(r repository.PublishingGroupStore, admin bool) *apperrors.Error {
		if !s.enabled || !admin {
			return nil
		}
		manageable = true
		var err *apperrors.Error
		if groups, err = r.Groups(ctx, tenant); err != nil {
			return err
		}
		channels, err = r.Channels(ctx, tenant, publishingPlatforms())
		return err
	})
	return manageable, groups, channels, err
}

// Access returns the channels the actor can see and what they may do on each.
func (s *PublishingGroupService) Access(ctx context.Context, tenant, actor string) ([]types.ChannelAccess, *apperrors.Error) {
	result := []types.ChannelAccess{}
	err := s.within(ctx, tenant, actor, func(r repository.PublishingGroupStore, admin bool) *apperrors.Error {
		if !s.enabled {
			return nil
		}
		groups, err := r.Groups(ctx, tenant)
		if err != nil {
			return err
		}
		channels, err := r.Channels(ctx, tenant, publishingPlatforms())
		if err != nil {
			return err
		}
		result = types.ResolvePublishingAccess(admin, actor, channels, groups)
		return nil
	})
	return result, err
}

func normalizeGroup(ctx context.Context, input *types.PublishingGroupInput) *apperrors.Error {
	bad := func(detail string) *apperrors.Error { return apperrors.ErrBadRequest(ctx).SetDetail(detail) }
	input.Name = strings.TrimSpace(input.Name)
	if n := utf8.RuneCountInString(input.Name); !utf8.ValidString(input.Name) || n < 1 || n > types.PublishingGroupMaxName {
		return bad(fmt.Sprintf("name must be 1-%d characters", types.PublishingGroupMaxName))
	}
	if len(input.ChannelIDs) > types.PublishingGroupMaxChannels || len(input.Members) > types.PublishingGroupMaxMembers {
		return bad("too many channels or members")
	}
	channels := slices.Clone(input.ChannelIDs)
	slices.Sort(channels)
	input.ChannelIDs = slices.Compact(channels)
	for _, id := range input.ChannelIDs {
		if _, err := uuid.Parse(id); err != nil {
			return bad("invalid channel ID")
		}
	}
	seen := map[string]bool{}
	for _, m := range input.Members {
		if m.UserID == "" || seen[m.UserID] || !types.ValidPublishingRole(m.Role) {
			return bad("members must be unique, each with a role: manager, approver, editor or viewer")
		}
		seen[m.UserID] = true
	}
	return nil
}

// Create adds a group.
func (s *PublishingGroupService) Create(ctx context.Context, tenant, actor string, input types.PublishingGroupInput) (*types.PublishingGroup, *apperrors.Error) {
	return s.save(ctx, tenant, actor, "", input)
}

// Update replaces a group; a stale ExpectedVersion is a conflict.
func (s *PublishingGroupService) Update(ctx context.Context, tenant, actor, id string, input types.PublishingGroupInput) (*types.PublishingGroup, *apperrors.Error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("invalid channel group ID")
	}
	return s.save(ctx, tenant, actor, id, input)
}

func (s *PublishingGroupService) save(ctx context.Context, tenant, actor, id string, input types.PublishingGroupInput) (*types.PublishingGroup, *apperrors.Error) {
	if err := normalizeGroup(ctx, &input); err != nil {
		return nil, err
	}
	var result *types.PublishingGroup
	err := s.manage(ctx, tenant, actor, func(r repository.PublishingGroupStore) *apperrors.Error {
		users := make([]string, len(input.Members))
		for i, m := range input.Members {
			users[i] = m.UserID
		}
		invalid, err := r.InvalidReference(ctx, tenant, input.ChannelIDs, users)
		if err != nil {
			return err
		}
		if invalid {
			return apperrors.ErrBadRequest(ctx).SetDetail("every channel and member must belong to this workspace")
		}
		groups, err := r.Groups(ctx, tenant)
		if err != nil {
			return err
		}
		now := s.now()
		group := types.PublishingGroup{ID: uuid.NewString(), TenantID: tenant, CreatedAt: now, Version: 1}
		action := "publishing_group.created"
		if id == "" {
			if len(groups) >= types.PublishingGroupMaxPerTenant {
				return apperrors.ErrConflict(ctx, "channel groups", fmt.Sprintf("reached the limit of %d", types.PublishingGroupMaxPerTenant))
			}
		} else {
			i := slices.IndexFunc(groups, func(g types.PublishingGroup) bool { return g.ID == id })
			if i < 0 {
				return apperrors.ErrNotFound(ctx, "channel group", "not found")
			}
			if groups[i].Version != input.ExpectedVersion {
				return apperrors.ErrConflict(ctx, "channel group", "changed; refresh before retrying")
			}
			group, action = groups[i], "publishing_group.updated"
			group.Version++
		}
		group.Name, group.RequireApproval, group.ChannelIDs, group.Members, group.UpdatedAt = input.Name, input.RequireApproval, input.ChannelIDs, input.Members, now
		if err := r.SaveGroup(ctx, group); err != nil {
			return err
		}
		result = &group
		return r.Audit(ctx, tenant, actor, action, "publishing_group", group.ID, map[string]any{"version": group.Version, "require_approval": group.RequireApproval, "channel_ids": group.ChannelIDs, "members": group.Members})
	})
	return result, err
}

// Delete removes a group; a stale expected version is a conflict.
func (s *PublishingGroupService) Delete(ctx context.Context, tenant, actor, id string, expected int64) *apperrors.Error {
	if _, err := uuid.Parse(id); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("invalid channel group ID")
	}
	return s.manage(ctx, tenant, actor, func(r repository.PublishingGroupStore) *apperrors.Error {
		if err := r.DeleteGroup(ctx, tenant, id, expected); err != nil {
			return err
		}
		return r.Audit(ctx, tenant, actor, "publishing_group.deleted", "publishing_group", id, map[string]any{"version": expected})
	})
}

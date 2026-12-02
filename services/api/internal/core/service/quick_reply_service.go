package service

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// QuickReplyService owns the tenant's quick replies: canned replies staff insert into a conversation. Every active
// member reads them; only the tenant owner creates, edits or deletes them, with an optimistic version. Titles are
// unique per tenant case-insensitively and a tenant keeps at most types.QuickReplyMaxPerTenant of them.
type QuickReplyService struct {
	store repository.QuickReplyStore
	now   func() time.Time
}

func NewQuickReplyService(store repository.QuickReplyStore) *QuickReplyService {
	return &QuickReplyService{store: store, now: func() time.Time { return time.Now().UTC() }}
}

func (s *QuickReplyService) within(ctx context.Context, tenant, actor string, owner bool, fn func(repository.QuickReplyStore) *apperrors.Error) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	return s.store.WithinQuickReplies(ctx, func(r repository.QuickReplyStore) *apperrors.Error {
		scope, err := r.Scope(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if !scope.Active || !scope.Member {
			return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
		}
		if owner && !scope.Owner {
			return apperrors.ErrForbidden(ctx).SetDetail("only the tenant owner can change quick replies")
		}
		return fn(r)
	})
}

func normalizeQuickReply(ctx context.Context, input *types.QuickReplyInput) *apperrors.Error {
	input.Title, input.Body = strings.TrimSpace(input.Title), strings.TrimSpace(input.Body)
	if !utf8.ValidString(input.Title) || !utf8.ValidString(input.Body) {
		return apperrors.ErrBadRequest(ctx).SetDetail("title and body must be valid UTF-8 text")
	}
	if n := utf8.RuneCountInString(input.Title); n < 1 || n > types.QuickReplyMaxTitle {
		return apperrors.ErrBadRequest(ctx).SetDetail(fmt.Sprintf("title must be 1-%d characters", types.QuickReplyMaxTitle))
	}
	if n := utf8.RuneCountInString(input.Body); n < 1 || n > types.QuickReplyMaxBody {
		return apperrors.ErrBadRequest(ctx).SetDetail(fmt.Sprintf("body must be 1-%d characters", types.QuickReplyMaxBody))
	}
	return nil
}

func quickReplyID(ctx context.Context, id string) *apperrors.Error {
	if _, err := uuid.Parse(id); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("invalid quick reply ID")
	}
	return nil
}

func staleQuickReply(ctx context.Context) *apperrors.Error {
	return apperrors.ErrConflict(ctx, "quick reply", "changed; refresh before retrying")
}

// List returns every quick reply of the tenant, ordered by case-insensitive title then id.
func (s *QuickReplyService) List(ctx context.Context, tenant, actor string) ([]types.QuickReply, *apperrors.Error) {
	var result []types.QuickReply
	err := s.within(ctx, tenant, actor, false, func(r repository.QuickReplyStore) *apperrors.Error {
		items, err := r.QuickReplies(ctx, tenant)
		result = items
		return err
	})
	return result, err
}

// Create adds a quick reply as the tenant owner. A duplicate title (case-insensitive) or a full tenant is a conflict.
func (s *QuickReplyService) Create(ctx context.Context, tenant, actor string, input types.QuickReplyInput) (*types.QuickReply, *apperrors.Error) {
	if err := normalizeQuickReply(ctx, &input); err != nil {
		return nil, err
	}
	var result *types.QuickReply
	err := s.within(ctx, tenant, actor, true, func(r repository.QuickReplyStore) *apperrors.Error {
		count, err := r.LockedQuickReplyCount(ctx, tenant)
		if err != nil {
			return err
		}
		if count >= types.QuickReplyMaxPerTenant {
			return apperrors.ErrConflict(ctx, "quick replies", fmt.Sprintf("reached the limit of %d per tenant", types.QuickReplyMaxPerTenant))
		}
		now := s.now()
		reply := types.QuickReply{ID: uuid.NewString(), TenantID: tenant, Title: input.Title, Body: input.Body, Version: 1,
			CreatedBy: actor, UpdatedBy: actor, CreatedAt: now, UpdatedAt: now}
		if err := r.InsertQuickReply(ctx, reply); err != nil {
			return err
		}
		result = &reply
		return r.Audit(ctx, tenant, actor, "quick_reply.created", "quick_reply", reply.ID, map[string]any{"version": reply.Version})
	})
	return result, err
}

// Update rewrites a quick reply as the tenant owner; a stale ExpectedVersion is a conflict. Saving unchanged content
// keeps the version.
func (s *QuickReplyService) Update(ctx context.Context, tenant, actor, id string, input types.QuickReplyInput) (*types.QuickReply, *apperrors.Error) {
	if err := quickReplyID(ctx, id); err != nil {
		return nil, err
	}
	if err := normalizeQuickReply(ctx, &input); err != nil {
		return nil, err
	}
	var result *types.QuickReply
	err := s.within(ctx, tenant, actor, true, func(r repository.QuickReplyStore) *apperrors.Error {
		reply, err := r.QuickReply(ctx, tenant, id, true)
		if err != nil {
			return err
		}
		if reply.Version != input.ExpectedVersion {
			return staleQuickReply(ctx)
		}
		if reply.Title == input.Title && reply.Body == input.Body {
			result = reply
			return nil
		}
		reply.Title, reply.Body, reply.Version, reply.UpdatedBy, reply.UpdatedAt = input.Title, input.Body, reply.Version+1, actor, s.now()
		if err := r.SaveQuickReply(ctx, *reply); err != nil {
			return err
		}
		result = reply
		return r.Audit(ctx, tenant, actor, "quick_reply.updated", "quick_reply", id, map[string]any{"version": reply.Version})
	})
	return result, err
}

// Delete removes a quick reply as the tenant owner; a stale expected version is a conflict.
func (s *QuickReplyService) Delete(ctx context.Context, tenant, actor, id string, expected int64) *apperrors.Error {
	if err := quickReplyID(ctx, id); err != nil {
		return err
	}
	return s.within(ctx, tenant, actor, true, func(r repository.QuickReplyStore) *apperrors.Error {
		reply, err := r.QuickReply(ctx, tenant, id, true)
		if err != nil {
			return err
		}
		if reply.Version != expected {
			return staleQuickReply(ctx)
		}
		if err := r.DeleteQuickReply(ctx, tenant, id, expected); err != nil {
			return err
		}
		return r.Audit(ctx, tenant, actor, "quick_reply.deleted", "quick_reply", id, map[string]any{"version": reply.Version})
	})
}

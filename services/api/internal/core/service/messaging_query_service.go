package service

import (
	"context"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// MessagingQueryService is the read side of messaging: it never mutates state.
type MessagingQueryService struct {
	repo  repository.MessagingQueryStore
	media MediaCatalog
}

func NewMessagingQueryService(repo repository.MessagingQueryStore) *MessagingQueryService {
	return &MessagingQueryService{repo: repo}
}

// WithMedia resolves attachment status and presigned URLs, and avatar URLs, after each read. Without it attachments
// read as unavailable and threads have no avatar URL.
func (s *MessagingQueryService) WithMedia(media MediaCatalog) *MessagingQueryService {
	s.media = media
	return s
}
func (s *MessagingQueryService) authorized(ctx context.Context, tenant, actor string, fn func(repository.MessagingQueryStore) *apperrors.Error) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	return s.repo.ReadWithin(ctx, func(r repository.MessagingQueryStore) *apperrors.Error {
		scope, err := r.ReadScope(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if !scope.Active || !scope.Member {
			return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
		}
		return fn(r)
	})
}
func messagingQuery(ctx context.Context, q types.MessagingQuery) *apperrors.Error {
	if q.Limit < 1 || q.Limit > 100 {
		return apperrors.ErrBadRequest(ctx).SetDetail("limit must be between 1 and 100")
	}
	if q.Sort != "" && q.Sort != "newest" && q.Sort != "priority" {
		return apperrors.ErrBadRequest(ctx).SetDetail("sort must be newest or priority")
	}
	if q.Cursor != "" {
		cursor := q.Cursor
		if q.Sort == "priority" {
			if _, id, ok := types.ParseRankCursor(cursor); ok {
				cursor = id
			} else {
				cursor = ""
			}
		}
		if _, err := uuid.Parse(cursor); err != nil {
			return apperrors.ErrBadRequest(ctx).SetDetail("invalid cursor")
		}
	}
	if q.AgentID != "" {
		if _, err := uuid.Parse(q.AgentID); err != nil {
			return apperrors.ErrBadRequest(ctx).SetDetail("invalid agent_id")
		}
	}
	switch q.Filter {
	case "", types.FilterAll, types.FilterMine, types.FilterWaiting, types.FilterBot, types.FilterReview:
		return nil
	}
	return apperrors.ErrBadRequest(ctx).SetDetail("invalid conversation filter")
}
func (s *MessagingQueryService) Conversations(ctx context.Context, tenant, actor string, input types.MessagingQuery) (types.MessagingPage, *apperrors.Error) {
	var result types.MessagingPage
	if err := messagingQuery(ctx, input); err != nil {
		return result, err
	}
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingQueryStore) *apperrors.Error {
		var err *apperrors.Error
		result, err = r.Conversations(ctx, tenant, actor, input)
		return err
	})
	if err == nil {
		threads := make([]*types.MessagingThread, len(result.Items))
		for i := range result.Items {
			threads[i] = &result.Items[i].Thread
		}
		s.resolveMedia(ctx, tenant, threads, nil)
	}
	return result, err
}
func (s *MessagingQueryService) Detail(ctx context.Context, tenant, actor, id string, input types.MessagingQuery) (types.MessagingDetail, *apperrors.Error) {
	var result types.MessagingDetail
	if err := messagingQuery(ctx, input); err != nil {
		return result, err
	}
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingQueryStore) *apperrors.Error {
		thread, err := r.Thread(ctx, tenant, id, false)
		if err != nil {
			return err
		}
		turn, err := r.LatestTurn(ctx, tenant, id)
		if err != nil {
			return err
		}
		result.Conversation = types.MessagingConversation{Thread: *thread, Turn: turn}
		if result.Routing, err = r.ThreadRouting(ctx, tenant, id); err != nil {
			return err
		}
		result.Messages, result.NextCursor, err = r.Messages(ctx, tenant, id, input)
		if err != nil || turn == nil {
			return err
		}
		if result.Proposals, err = r.LiveProposals(ctx, tenant, turn.ID); err != nil {
			return err
		}
		// Staleness is derived from the session: a proposal of a session that has closed cannot be sent.
		for i := range result.Proposals {
			result.Proposals[i].Stale = result.Proposals[i].Proposal.Stale(*turn)
		}
		return nil
	})
	if err == nil {
		// Outside the read transaction: no network I/O while a transaction is open.
		s.resolveMedia(ctx, tenant, []*types.MessagingThread{&result.Conversation.Thread}, result.Messages)
	}
	return result, err
}

// Sessions lists a conversation's sessions newest first with their handler, their range of message numbers, message
// count, first message and the orders created from Desk during each one. Every active member may read them, like the conversation itself.
func (s *MessagingQueryService) Sessions(ctx context.Context, tenant, actor, thread string, input types.MessagingQuery) (types.MessagingSessionPage, *apperrors.Error) {
	var result types.MessagingSessionPage
	input.Filter = ""
	if err := messagingQuery(ctx, input); err != nil {
		return result, err
	}
	if _, err := uuid.Parse(thread); err != nil {
		return result, apperrors.ErrBadRequest(ctx).SetDetail("valid conversation ID required")
	}
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingQueryStore) *apperrors.Error {
		// Resolving the thread inside the tenant first keeps another tenant's conversation not found.
		if _, err := r.Thread(ctx, tenant, thread, false); err != nil {
			return err
		}
		var err *apperrors.Error
		result, err = r.Sessions(ctx, tenant, thread, input)
		return err
	})
	return result, err
}

// Summary returns the tenant-wide Desk notification state: the conversations that need a person (threads waiting for
// a member, and bot answers waiting for review). Every member sees the same counts, from the conversation read model;
// who may take a waiting conversation is decided when they act (E8).
func (s *MessagingQueryService) Summary(ctx context.Context, tenant, actor string) (types.MessagingSummary, *apperrors.Error) {
	var result types.MessagingSummary
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingQueryStore) *apperrors.Error {
		var err *apperrors.Error
		result, err = r.Summary(ctx, tenant)
		return err
	})
	return result, err
}

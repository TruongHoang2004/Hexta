package service

import (
	"context"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// AgentService reads the tenant's agent model foundation (agents, teams, inboxes) for every active member. It is
// read-only: the rows are kept in sync by the member, channel connection and reply-mode write paths, and no
// conversation behavior reads them yet (agent-based conversation migration P2).
type AgentService struct {
	store repository.AgentStore
}

func NewAgentService(store repository.AgentStore) *AgentService {
	return &AgentService{store: store}
}

func (s *AgentService) read(ctx context.Context, tenant, actor string, fn func(repository.AgentStore) *apperrors.Error) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	return s.store.WithinAgents(ctx, func(r repository.AgentStore) *apperrors.Error {
		scope, err := r.Scope(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if !scope.Active || !scope.Member {
			return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
		}
		return fn(r)
	})
}

func (s *AgentService) Agents(ctx context.Context, tenant, actor string) ([]types.Agent, *apperrors.Error) {
	var result []types.Agent
	err := s.read(ctx, tenant, actor, func(r repository.AgentStore) (err *apperrors.Error) {
		result, err = r.Agents(ctx, tenant)
		return err
	})
	return result, err
}

func (s *AgentService) Teams(ctx context.Context, tenant, actor string) ([]types.Team, *apperrors.Error) {
	var result []types.Team
	err := s.read(ctx, tenant, actor, func(r repository.AgentStore) (err *apperrors.Error) {
		result, err = r.Teams(ctx, tenant)
		return err
	})
	return result, err
}

func (s *AgentService) Inboxes(ctx context.Context, tenant, actor string) ([]types.Inbox, *apperrors.Error) {
	var result []types.Inbox
	err := s.read(ctx, tenant, actor, func(r repository.AgentStore) (err *apperrors.Error) {
		result, err = r.Inboxes(ctx, tenant)
		return err
	})
	return result, err
}

// Bots lists the tenant's bots with the inboxes each one serves (P7b).
func (s *AgentService) Bots(ctx context.Context, tenant, actor string) ([]types.Bot, *apperrors.Error) {
	var result []types.Bot
	err := s.read(ctx, tenant, actor, func(r repository.AgentStore) (err *apperrors.Error) {
		result, err = r.Bots(ctx, tenant)
		return err
	})
	return result, err
}

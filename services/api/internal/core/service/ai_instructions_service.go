package service

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// AIInstructionsService owns the tenant owner's free-text instructions for the AI that drafts replies (owner request
// 2026-12-03): tone, how to address customers, greetings and closings, what to emphasize. Every active member reads
// them; only the tenant owner changes them, with an optimistic version. They only shape the wording of AI-drafted
// replies: the reply router sends them to the AI service as run constraints, and prices, policies, facts and every
// send decision stay with Go. The text cannot contain curly braces, so it never looks like a template variable.
type AIInstructionsService struct {
	store repository.AIInstructionsStore
	now   func() time.Time
}

func NewAIInstructionsService(store repository.AIInstructionsStore) *AIInstructionsService {
	return &AIInstructionsService{store: store, now: func() time.Time { return time.Now().UTC() }}
}

func (s *AIInstructionsService) within(ctx context.Context, tenant, actor string, owner bool, fn func(repository.AIInstructionsStore) *apperrors.Error) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	return s.store.WithinAIInstructions(ctx, func(r repository.AIInstructionsStore) *apperrors.Error {
		scope, err := r.Scope(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if !scope.Active || !scope.Member {
			return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
		}
		if owner && !scope.Owner {
			return apperrors.ErrForbidden(ctx).SetDetail("only the tenant owner can change the AI instructions")
		}
		return fn(r)
	})
}

// normalizeAIInstructions trims the text and enforces its limits. An empty text is valid: it clears the instructions.
func normalizeAIInstructions(ctx context.Context, text string) (string, *apperrors.Error) {
	text = strings.TrimSpace(text)
	if !utf8.ValidString(text) {
		return "", apperrors.ErrBadRequest(ctx).SetDetail("instructions must be valid UTF-8 text")
	}
	if utf8.RuneCountInString(text) > types.AIInstructionsMaxRunes {
		return "", apperrors.ErrBadRequest(ctx).SetDetail(fmt.Sprintf("instructions must be at most %d characters", types.AIInstructionsMaxRunes))
	}
	for _, r := range text {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return "", apperrors.ErrBadRequest(ctx).SetDetail("instructions must not contain control characters other than newline and tab")
		}
		if r == '{' || r == '}' {
			return "", apperrors.ErrBadRequest(ctx).SetDetail("instructions must not contain curly braces")
		}
	}
	return text, nil
}

// Get returns the tenant's AI instructions; version 0 means the owner never saved any.
func (s *AIInstructionsService) Get(ctx context.Context, tenant, actor string) (types.AIInstructions, *apperrors.Error) {
	var result types.AIInstructions
	err := s.within(ctx, tenant, actor, false, func(r repository.AIInstructionsStore) *apperrors.Error {
		value, err := r.AIInstructions(ctx, tenant, false)
		result = value
		return err
	})
	return result, err
}

// Update replaces the instructions as the tenant owner. ExpectedVersion is the version the owner saw (0 before the
// first save); a stale version is a conflict. Saving the current text again is a no-op that keeps the version.
func (s *AIInstructionsService) Update(ctx context.Context, tenant, actor string, input types.AIInstructionsUpdate) (types.AIInstructions, *apperrors.Error) {
	if input.ExpectedVersion < 0 {
		return types.AIInstructions{}, apperrors.ErrBadRequest(ctx).SetDetail("expected_version must not be negative")
	}
	text, verr := normalizeAIInstructions(ctx, input.Instructions)
	if verr != nil {
		return types.AIInstructions{}, verr
	}
	var result types.AIInstructions
	err := s.within(ctx, tenant, actor, true, func(r repository.AIInstructionsStore) *apperrors.Error {
		current, err := r.AIInstructions(ctx, tenant, true)
		if err != nil {
			return err
		}
		if current.Version != input.ExpectedVersion {
			return apperrors.ErrConflict(ctx, "AI instructions", "changed; refresh before retrying")
		}
		if current.Instructions == text {
			result = current
			return nil
		}
		next := types.AIInstructions{TenantID: tenant, Instructions: text, Version: current.Version + 1, UpdatedBy: actor, UpdatedAt: s.now()}
		if err := r.SaveAIInstructions(ctx, next, current.Version == 0); err != nil {
			return err
		}
		result = next
		// The audit records the change, not the text.
		return r.Audit(ctx, tenant, actor, "ai_instructions.updated", "tenant_ai_instructions", tenant, map[string]any{
			"version": next.Version, "characters": utf8.RuneCountInString(text),
		})
	})
	return result, err
}

// TenantInstructions is the reply router's read of the tenant's current instructions (empty when none are saved).
// It is an internal read on behalf of the router, which already checked the tenant's reply mode, so it takes no actor.
func (s *AIInstructionsService) TenantInstructions(ctx context.Context, tenant string) (string, *apperrors.Error) {
	value, err := s.store.AIInstructions(ctx, tenant, false)
	if err != nil {
		return "", err
	}
	return value.Instructions, nil
}

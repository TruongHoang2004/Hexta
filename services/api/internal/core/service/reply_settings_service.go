package service

import (
	"context"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// ReplySettingsService owns the tenant's bot reply mode (MVP 5 FR-5.1, owner decisions 2026-11-26): off (the
// default), suggest or auto_send. Every member may read it; only the tenant owner changes it, with an optimistic
// version. The mode is read again by ingress, the router and proposal commands at the moment they act, so a change
// applies to the next customer message or routing decision. A change never moves existing turns and never sends
// existing proposals: after a switch to off, a turn still under bot handling keeps its pending proposal and is
// handed to staff (reason bot_off) by its next customer message or still-queued routing job.
type ReplySettingsService struct {
	store repository.ReplySettingsStore
	now   func() time.Time
}

func NewReplySettingsService(store repository.ReplySettingsStore) *ReplySettingsService {
	return &ReplySettingsService{store: store, now: func() time.Time { return time.Now().UTC() }}
}

func (s *ReplySettingsService) within(ctx context.Context, tenant, actor string, fn func(repository.ReplySettingsStore, types.MessagingScope) *apperrors.Error) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	return s.store.WithinReplySettings(ctx, func(r repository.ReplySettingsStore) *apperrors.Error {
		scope, err := r.Scope(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if !scope.Active || !scope.Member {
			return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
		}
		return fn(r, scope)
	})
}

// Get returns the current reply mode with the AI answer readiness; Configured=false means the owner never saved one
// (the mode reads as off).
func (s *ReplySettingsService) Get(ctx context.Context, tenant, actor string) (types.ReplySettingsView, *apperrors.Error) {
	var result types.ReplySettingsView
	err := s.within(ctx, tenant, actor, func(r repository.ReplySettingsStore, _ types.MessagingScope) *apperrors.Error {
		settings, err := r.ReplySettings(ctx, tenant, false)
		if err != nil {
			return err
		}
		stats, err := s.stats(ctx, r, tenant)
		result = types.ReplySettingsView{ReplySettings: settings, Stats: stats}
		return err
	})
	return result, err
}

func (s *ReplySettingsService) stats(ctx context.Context, r repository.ReplySettingsStore, tenant string) (types.AIAnswerStats, *apperrors.Error) {
	now := s.now()
	return r.AIAnswerStats(ctx, tenant, now.Add(-types.AutoAnswerWindow), now.Add(-24*time.Hour))
}

// Update changes the reply mode and the AI answer opt-in as the tenant owner. ExpectedVersion is the version the
// owner saw (0 before the first save); a stale version is a conflict. Saving the current values again (including
// off on a tenant that never saved a mode) is a no-op that keeps the version. The AI answer opt-in (owner decision
// 2026-11-30) can be turned on only in auto_send mode and only while staff-reviewed AI answers meet the readiness bar
// (types.AIAnswerStats.Ready); any mode other than auto_send clears it, so leaving auto_send needs a fresh opt-in.
func (s *ReplySettingsService) Update(ctx context.Context, tenant, actor string, input types.ReplySettingsUpdate) (types.ReplySettingsView, *apperrors.Error) {
	if !types.ValidReplyMode(input.Mode) {
		return types.ReplySettingsView{}, apperrors.ErrBadRequest(ctx).SetDetail("reply_mode must be off, suggest or auto_send")
	}
	if input.ExpectedVersion < 0 {
		return types.ReplySettingsView{}, apperrors.ErrBadRequest(ctx).SetDetail("expected_version must not be negative")
	}
	if input.AutoSendAnswers != nil && *input.AutoSendAnswers && input.Mode != types.ReplyModeAutoSend {
		return types.ReplySettingsView{}, apperrors.ErrBadRequest(ctx).SetDetail("auto_send_answers requires reply_mode auto_send")
	}
	var result types.ReplySettingsView
	err := s.within(ctx, tenant, actor, func(r repository.ReplySettingsStore, scope types.MessagingScope) *apperrors.Error {
		if !scope.Owner {
			return apperrors.ErrForbidden(ctx).SetDetail("only the tenant owner can change the reply mode")
		}
		current, err := r.ReplySettings(ctx, tenant, true)
		if err != nil {
			return err
		}
		if current.Version != input.ExpectedVersion {
			return apperrors.ErrConflict(ctx, "reply settings", "changed; refresh before retrying")
		}
		stats, err := s.stats(ctx, r, tenant)
		if err != nil {
			return err
		}
		answers := current.AutoSendAnswers
		if input.AutoSendAnswers != nil {
			answers = *input.AutoSendAnswers
		}
		if input.Mode != types.ReplyModeAutoSend {
			answers = false
		}
		if answers && !current.AutoSendAnswers && !stats.Ready() {
			return apperrors.ErrConflict(ctx, "automatic AI answers", "are not ready: staff must first review enough AI answers in suggest or auto_send mode and send most of them unedited")
		}
		if current.Mode == input.Mode && current.AutoSendAnswers == answers {
			result = types.ReplySettingsView{ReplySettings: current, Stats: stats}
			return nil
		}
		next := types.ReplySettings{TenantID: tenant, Mode: input.Mode, AutoSendAnswers: answers, Configured: true, Version: current.Version + 1, UpdatedBy: actor, UpdatedAt: s.now()}
		if err := r.SaveReplySettings(ctx, next, !current.Configured); err != nil {
			return err
		}
		result = types.ReplySettingsView{ReplySettings: next, Stats: stats}
		if current.Mode != next.Mode {
			// Mirror the mode on the agent model (not read by any behavior yet) in the same transaction.
			if err := r.SyncBotAgent(ctx, tenant, types.BotAgentStateFor(next.Mode)); err != nil {
				return err
			}
			if err := r.Audit(ctx, tenant, actor, "messaging.reply_mode_changed", "tenant_reply_settings", tenant, map[string]any{
				"before": current.Mode, "before_configured": current.Configured, "after": next.Mode, "version": next.Version,
			}); err != nil {
				return err
			}
		}
		if current.AutoSendAnswers != next.AutoSendAnswers {
			return r.Audit(ctx, tenant, actor, "messaging.auto_send_answers_changed", "tenant_reply_settings", tenant, map[string]any{
				"before": current.AutoSendAnswers, "after": next.AutoSendAnswers, "version": next.Version,
				"reviewed": stats.Reviewed, "accepted": stats.Accepted,
			})
		}
		return nil
	})
	return result, err
}

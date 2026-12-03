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
// version. Since the agent conversation migration P4 the mode is a facade over the default inbox's routing rule (its
// first agent and that bot agent's status and review policy), which ingress, the router and proposal commands read at
// the moment they act, so a change applies to the next customer message or routing decision. tenant_reply_settings
// keeps the version, the auto_send_answers opt-in and a mirror of the mode (for rollback); every change takes its row
// lock first, so rule changes are serialized with each other and with automatic AI answers. A change never moves
// existing turns and never sends existing proposals: after a switch to off, a turn still under bot handling keeps its
// pending proposal and is handed to staff (reason bot_off) by its next customer message or still-queued routing job.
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

// currentSettings reads the settings row (locked when lock) with the mode derived from the default inbox routing rule.
func currentSettings(ctx context.Context, r repository.ReplySettingsStore, tenant string, lock bool) (types.ReplySettings, *apperrors.Error) {
	settings, err := r.ReplySettings(ctx, tenant, lock)
	if err != nil {
		return settings, err
	}
	routing, err := r.DefaultInboxRouting(ctx, tenant)
	if err != nil {
		return settings, err
	}
	settings.Mode = routing.ReplyMode()
	return settings, nil
}

// Get returns the current reply mode (derived from the default inbox) with the AI answer readiness; Configured=false
// means the owner never saved one (the mode then reads as off).
func (s *ReplySettingsService) Get(ctx context.Context, tenant, actor string) (types.ReplySettingsView, *apperrors.Error) {
	var result types.ReplySettingsView
	err := s.within(ctx, tenant, actor, func(r repository.ReplySettingsStore, _ types.MessagingScope) *apperrors.Error {
		settings, err := currentSettings(ctx, r, tenant, false)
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
		current, err := currentSettings(ctx, r, tenant, true)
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
		if answers && !current.AutoSendAnswers && input.Mode == types.ReplyModeAutoSend && !stats.Ready() {
			return apperrors.ErrConflict(ctx, "automatic AI answers", "are not ready: staff must first review enough AI answers in suggest or auto_send mode and send most of them unedited")
		}
		next, err := s.applyMode(ctx, r, tenant, actor, current, input.Mode, answers, stats, "reply_mode")
		result = types.ReplySettingsView{ReplySettings: next, Stats: stats}
		return err
	})
	return result, err
}

// applyMode is the one write of a routing rule change through the reply mode: it saves the settings row (mode mirror,
// opt-in, version), applies the mode to the default bot agent and default inbox (types.BotAgentStateFor) and audits.
// The caller holds the settings row lock and passes current with its mode derived from the default inbox. answers is
// cleared outside auto_send. Unchanged values are a no-op that keeps the version. source names the endpoint in the
// audit.
func (s *ReplySettingsService) applyMode(ctx context.Context, r repository.ReplySettingsStore, tenant, actor string, current types.ReplySettings, mode string, answers bool, stats types.AIAnswerStats, source string) (types.ReplySettings, *apperrors.Error) {
	if mode != types.ReplyModeAutoSend {
		answers = false
	}
	if current.Mode == mode && current.AutoSendAnswers == answers {
		return current, nil
	}
	next := types.ReplySettings{TenantID: tenant, Mode: mode, AutoSendAnswers: answers, Configured: true, Version: current.Version + 1, UpdatedBy: actor, UpdatedAt: s.now()}
	if err := r.SaveReplySettings(ctx, next, !current.Configured); err != nil {
		return current, err
	}
	if current.Mode != next.Mode {
		// The default inbox and its bot agent are the routing rule every decision reads, in the same transaction.
		if err := r.SyncBotAgent(ctx, tenant, types.BotAgentStateFor(next.Mode)); err != nil {
			return current, err
		}
		if err := r.Audit(ctx, tenant, actor, "messaging.reply_mode_changed", "tenant_reply_settings", tenant, map[string]any{
			"before": current.Mode, "before_configured": current.Configured, "after": next.Mode, "version": next.Version, "source": source,
		}); err != nil {
			return current, err
		}
	}
	if current.AutoSendAnswers != next.AutoSendAnswers {
		if err := r.Audit(ctx, tenant, actor, "messaging.auto_send_answers_changed", "tenant_reply_settings", tenant, map[string]any{
			"before": current.AutoSendAnswers, "after": next.AutoSendAnswers, "version": next.Version,
			"reviewed": stats.Reviewed, "accepted": stats.Accepted,
		}); err != nil {
			return current, err
		}
	}
	return next, nil
}

// UpdateInbox changes an inbox's routing rule as the tenant owner (agent conversation P4): whether the bot takes new
// conversations, whether its replies wait for review and the fallback team. It is a full replacement without an
// optimistic version (inboxes have none yet); it is serialized with reply-mode changes by the settings row lock.
// While one bot agent serves the tenant's one inbox (owner defaults Q4/Q5) only the default inbox can be changed, and
// its bot settings are the reply mode: bot off is off (the review choice resets to required, as with reply mode off),
// bot on with review is suggest, without review auto_send. The change goes through the same write as the reply mode,
// so the version, the auto_send_answers opt-in (cleared outside auto_send) and the audit stay consistent.
func (s *ReplySettingsService) UpdateInbox(ctx context.Context, tenant, actor, inboxID string, input types.InboxUpdate) (types.InboxSettings, *apperrors.Error) {
	if _, err := uuid.Parse(inboxID); err != nil {
		return types.InboxSettings{}, apperrors.ErrBadRequest(ctx).SetDetail("valid inbox ID required")
	}
	if _, err := uuid.Parse(input.FallbackTeamID); err != nil {
		return types.InboxSettings{}, apperrors.ErrBadRequest(ctx).SetDetail("fallback_team_id must be a team ID")
	}
	var result types.InboxSettings
	err := s.within(ctx, tenant, actor, func(r repository.ReplySettingsStore, scope types.MessagingScope) *apperrors.Error {
		if !scope.Owner {
			return apperrors.ErrForbidden(ctx).SetDetail("only the tenant owner can change an inbox")
		}
		current, err := currentSettings(ctx, r, tenant, true)
		if err != nil {
			return err
		}
		inbox, err := r.Inbox(ctx, tenant, inboxID)
		if err != nil {
			return err
		}
		if !inbox.Default {
			return apperrors.ErrConflict(ctx, "inbox", "is not the default inbox; only the default inbox has a routing rule to change")
		}
		exists, err := r.TeamExists(ctx, tenant, input.FallbackTeamID)
		if err != nil {
			return err
		}
		if !exists {
			return apperrors.ErrBadRequest(ctx).SetDetail("fallback_team_id must be a team of this tenant")
		}
		stats, err := s.stats(ctx, r, tenant)
		if err != nil {
			return err
		}
		if _, err := s.applyMode(ctx, r, tenant, actor, current, types.ReplyModeFor(input.BotEnabled, input.ReviewRequired), current.AutoSendAnswers, stats, "inbox"); err != nil {
			return err
		}
		if inbox.FallbackTeamID != input.FallbackTeamID {
			if err := r.SetInboxFallbackTeam(ctx, tenant, inbox.ID, input.FallbackTeamID, s.now()); err != nil {
				return err
			}
			if err := r.Audit(ctx, tenant, actor, "messaging.inbox_updated", "inbox", inbox.ID, map[string]any{
				"before_fallback_team_id": inbox.FallbackTeamID, "after_fallback_team_id": input.FallbackTeamID,
			}); err != nil {
				return err
			}
		}
		updated, err := r.Inbox(ctx, tenant, inbox.ID)
		if err != nil {
			return err
		}
		routing, err := r.DefaultInboxRouting(ctx, tenant)
		result = types.InboxSettings{Inbox: *updated, Routing: routing}
		return err
	})
	return result, err
}

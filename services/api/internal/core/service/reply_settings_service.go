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
	// maintenance, when set, runs the turn realignment of a bot or inbox change after the settings transaction
	// commits (the public API never writes turns). Unset, the realignment runs inside the transaction.
	maintenance TurnMaintenance
}

// WithMaintenance defers turn realignment to the messaging command process, after the settings commit.
func (s *ReplySettingsService) WithMaintenance(m TurnMaintenance) *ReplySettingsService {
	s.maintenance = m
	return s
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
	var deferred []realignRequest
	err := s.store.WithinReplySettings(ctx, func(r repository.ReplySettingsStore) *apperrors.Error {
		// A retried transaction starts over, so its recorded requests do too.
		deferred = nil
		scope, err := r.Scope(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if !scope.Active || !scope.Member {
			return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
		}
		if s.maintenance != nil {
			r = &deferredRealign{ReplySettingsStore: r, out: &deferred}
		}
		return fn(r, scope)
	})
	if err != nil {
		return err
	}
	// The settings are committed; the cascade recomputes from them. If it fails the caller sees the error and the
	// turns keep their previous derived inbox and bot until the next realignment (see cmd/turn-assignment-check).
	for _, request := range deferred {
		if _, err := s.maintenance.RealignTurns(ctx, tenant, request.inbox, request.connection); err != nil {
			return err
		}
	}
	return nil
}

// currentSettings reads the settings row (locked when lock) with the mode and AI answer opt-ins derived from the
// default inbox routing rule: the opt-ins are those of the default inbox's bot (channel routing plan B1).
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
	settings.AutoSendAnswers, settings.AutoSendWrittenAnswers = routing.AutoSendAnswers, routing.AutoSendWrittenAnswers
	return settings, nil
}

// facadeBotAgent is the bot agent the reply-mode facade's AI answer opt-ins and readiness belong to: the default
// inbox's bot when it is an AI bot, else the default bot (which a switch to suggest or auto_send puts there).
func facadeBotAgent(ctx context.Context, r repository.ReplySettingsStore, tenant string) (string, *apperrors.Error) {
	routing, err := r.DefaultInboxRouting(ctx, tenant)
	if err != nil {
		return "", err
	}
	if routing.BotAgentID != "" && routing.BotKind == types.BotKindAI {
		return routing.BotAgentID, nil
	}
	return r.DefaultBotAgentID(ctx, tenant)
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
	agent, err := facadeBotAgent(ctx, r, tenant)
	if err != nil {
		return types.AIAnswerStats{}, err
	}
	if agent == "" {
		return types.AIAnswerStats{}, nil
	}
	return r.AIAnswerStats(ctx, tenant, agent, now.Add(-types.AutoAnswerWindow), now.Add(-24*time.Hour))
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
	if input.AutoSendWrittenAnswers != nil && *input.AutoSendWrittenAnswers && input.Mode != types.ReplyModeAutoSend {
		return types.ReplySettingsView{}, apperrors.ErrBadRequest(ctx).SetDetail("auto_send_written_answers requires reply_mode auto_send")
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
		written := current.AutoSendWrittenAnswers
		if input.AutoSendWrittenAnswers != nil {
			written = *input.AutoSendWrittenAnswers
		}
		enabling := (answers && !current.AutoSendAnswers) || (written && !current.AutoSendWrittenAnswers)
		if enabling && input.Mode == types.ReplyModeAutoSend && !stats.Ready() {
			return apperrors.ErrConflict(ctx, "automatic AI answers", "are not ready: staff must first review enough AI answers in suggest or auto_send mode and send most of them unedited")
		}
		if enabling && input.Mode == types.ReplyModeAutoSend {
			// The default bot's published playbook must also pass its test cases (owner decision B7).
			agent, err := r.DefaultBotAgentID(ctx, tenant)
			if err != nil {
				return err
			}
			if gated, passing, err := r.PlaybookTestsGate(ctx, tenant, agent); err != nil {
				return err
			} else if gated && !passing {
				return apperrors.ErrConflict(ctx, "automatic AI answers", "need the published playbook to pass the bot's test cases: run the tests on the published version first")
			}
		}
		next, err := s.applyMode(ctx, r, tenant, actor, current, input.Mode, types.ReplySettings{AutoSendAnswers: answers, AutoSendWrittenAnswers: written}, stats, "reply_mode")
		result = types.ReplySettingsView{ReplySettings: next, Stats: stats}
		return err
	})
	return result, err
}

// applyMode is the one write of a routing rule change through the reply mode: it saves the settings row (mode mirror,
// opt-in, version), applies the mode to the default bot agent and default inbox (types.BotAgentStateFor) and audits.
// The caller holds the settings row lock and passes current with its mode derived from the default inbox. answers is
// cleared outside auto_send. Unchanged values are a no-op that keeps the version. source names the endpoint in the
// audit. optIns carries the requested AutoSendAnswers and AutoSendWrittenAnswers; both are cleared outside auto_send.
func (s *ReplySettingsService) applyMode(ctx context.Context, r repository.ReplySettingsStore, tenant, actor string, current types.ReplySettings, mode string, optIns types.ReplySettings, stats types.AIAnswerStats, source string) (types.ReplySettings, *apperrors.Error) {
	answers, written := optIns.AutoSendAnswers, optIns.AutoSendWrittenAnswers
	if mode != types.ReplyModeAutoSend {
		answers, written = false, false
	}
	if current.Mode == mode && current.AutoSendAnswers == answers && current.AutoSendWrittenAnswers == written {
		return current, nil
	}
	next := types.ReplySettings{TenantID: tenant, Mode: mode, AutoSendAnswers: answers, AutoSendWrittenAnswers: written, Configured: true, Version: current.Version + 1, UpdatedBy: actor, UpdatedAt: s.now()}
	if err := r.SaveReplySettings(ctx, next, !current.Configured); err != nil {
		return current, err
	}
	if current.Mode != next.Mode {
		// The default inbox and its bot agent are the routing rule every decision reads, in the same transaction.
		if err := r.SyncBotAgent(ctx, tenant, types.BotAgentStateFor(next.Mode)); err != nil {
			return current, err
		}
	}
	if current.AutoSendAnswers != answers || current.AutoSendWrittenAnswers != written || current.Mode != next.Mode {
		// The opt-ins belong to the bot the default inbox now uses (channel routing plan B1).
		agent, err := facadeBotAgent(ctx, r, tenant)
		if err != nil {
			return current, err
		}
		if agent != "" {
			if err := r.SaveBotAutoAnswers(ctx, tenant, agent, answers, written); err != nil {
				return current, err
			}
		}
	}
	if current.Mode != next.Mode {
		// The default inbox's bot may have changed (P7b): realign its bot-handled turns.
		routing, err := r.DefaultInboxRouting(ctx, tenant)
		if err != nil {
			return current, err
		}
		if routing.InboxID != "" {
			if _, err := r.RealignTurns(ctx, tenant, routing.InboxID, ""); err != nil {
				return current, err
			}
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
	if current.AutoSendWrittenAnswers != next.AutoSendWrittenAnswers {
		if err := r.Audit(ctx, tenant, actor, "messaging.auto_send_written_answers_changed", "tenant_reply_settings", tenant, map[string]any{
			"before": current.AutoSendWrittenAnswers, "after": next.AutoSendWrittenAnswers, "version": next.Version,
			"reviewed": stats.Reviewed, "accepted": stats.Accepted,
		}); err != nil {
			return current, err
		}
	}
	return next, nil
}

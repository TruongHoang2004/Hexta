package service

import (
	"context"
	"strings"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// BotPlaybookService owns bot playbooks (tenant bot customization P1, design 2026-12-06): how each AI bot words its
// replies (persona and style). Every active member reads them; only the tenant owner changes them, with the
// playbook's optimistic version. A bot answers with its published version only; the draft never reaches customers.
// The playbook shapes wording: facts, prices, policies and every send decision stay with Go and the AI platform floor.
type BotPlaybookService struct {
	store repository.BotPlaybookStore
	now   func() time.Time
}

func NewBotPlaybookService(store repository.BotPlaybookStore) *BotPlaybookService {
	return &BotPlaybookService{store: store, now: func() time.Time { return time.Now().UTC() }}
}

// within runs fn in one transaction for an active member (the owner when owner is true) on an AI bot of the tenant.
func (s *BotPlaybookService) within(ctx context.Context, tenant, actor, bot string, owner bool, fn func(repository.BotPlaybookStore) *apperrors.Error) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	if _, err := uuid.Parse(bot); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid bot ID required")
	}
	return s.store.WithinBotPlaybooks(ctx, func(r repository.BotPlaybookStore) *apperrors.Error {
		scope, err := r.Scope(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if !scope.Active || !scope.Member {
			return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
		}
		if owner {
			allowed, err := mayConfigure(ctx, r, tenant, actor, scope)
			if err != nil {
				return err
			}
			if !allowed {
				return apperrors.ErrForbidden(ctx).SetDetail("only the tenant owner or a member allowed to configure bots can change a bot playbook")
			}
		}
		brain, err := r.BotBrain(ctx, tenant, bot)
		if err != nil {
			return err
		}
		if brain != types.BotKindAI {
			// Script and team bots never call the AI, so a playbook would have no effect.
			return apperrors.ErrBadRequest(ctx).SetDetail("only an AI bot has a playbook")
		}
		return fn(r)
	})
}

// mayConfigure reports whether the caller may change bot playbooks, use the playground and manage test cases: the
// tenant owner, or a member the owner granted (owner decision B4). Bot, inbox and reply-mode settings stay owner-only.
func mayConfigure(ctx context.Context, r repository.BotPlaybookStore, tenant, actor string, scope types.MessagingScope) (bool, *apperrors.Error) {
	if scope.Owner {
		return true, nil
	}
	return r.CanConfigureBots(ctx, tenant, actor)
}

// Access tells an active member what they may do with bot playbooks, so the screens show or hide their editors.
func (s *BotPlaybookService) Access(ctx context.Context, tenant, actor string) (types.BotConfigureAccess, *apperrors.Error) {
	var result types.BotConfigureAccess
	err := s.withScope(ctx, tenant, actor, false, func(r repository.BotPlaybookStore, scope types.MessagingScope) *apperrors.Error {
		allowed, err := mayConfigure(ctx, r, tenant, actor, scope)
		result = types.BotConfigureAccess{CanConfigure: allowed, Owner: scope.Owner}
		return err
	})
	return result, err
}

// Grants lists the members allowed to configure bots (owner only).
func (s *BotPlaybookService) Grants(ctx context.Context, tenant, actor string) ([]types.BotConfigureGrant, *apperrors.Error) {
	var result []types.BotConfigureGrant
	err := s.withScope(ctx, tenant, actor, true, func(r repository.BotPlaybookStore, _ types.MessagingScope) *apperrors.Error {
		value, err := r.ConfigureGrants(ctx, tenant)
		result = value
		return err
	})
	return result, err
}

// SetGrant allows or stops a member from configuring bots (owner only). The owner needs no grant; the target must be
// a member of the workspace. Both directions are idempotent.
func (s *BotPlaybookService) SetGrant(ctx context.Context, tenant, actor, user string, granted bool) *apperrors.Error {
	user = strings.TrimSpace(user)
	if user == "" || len(user) > 255 {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid user ID required")
	}
	return s.withScope(ctx, tenant, actor, true, func(r repository.BotPlaybookStore, _ types.MessagingScope) *apperrors.Error {
		if granted {
			member, err := r.MemberIsActive(ctx, tenant, user)
			if err != nil {
				return err
			}
			if !member {
				return apperrors.ErrNotFound(ctx, "member", "not found")
			}
		}
		if err := r.SetConfigureGrant(ctx, tenant, user, actor, granted, s.now()); err != nil {
			return err
		}
		return r.Audit(ctx, tenant, actor, "bot_configure.grant_changed", "tenant_member", user, map[string]any{"granted": granted})
	})
}

// withScope runs fn for an active member (the owner when owner is true) of the tenant, in one transaction.
func (s *BotPlaybookService) withScope(ctx context.Context, tenant, actor string, owner bool, fn func(repository.BotPlaybookStore, types.MessagingScope) *apperrors.Error) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	return s.store.WithinBotPlaybooks(ctx, func(r repository.BotPlaybookStore) *apperrors.Error {
		scope, err := r.Scope(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if !scope.Active || !scope.Member {
			return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
		}
		if owner && !scope.Owner {
			return apperrors.ErrForbidden(ctx).SetDetail("only the tenant owner can change who may configure bots")
		}
		return fn(r, scope)
	})
}

// Get returns the bot's playbook (version 0 without any change).
func (s *BotPlaybookService) Get(ctx context.Context, tenant, actor, bot string) (types.Playbook, *apperrors.Error) {
	var result types.Playbook
	err := s.within(ctx, tenant, actor, bot, false, func(r repository.BotPlaybookStore) *apperrors.Error {
		value, err := r.Playbook(ctx, tenant, bot, false)
		result = value
		return err
	})
	return result, err
}

// change locks the playbook, checks the expected version and lets fn change it; fn returns the audit action and
// details (empty action: nothing changed, the version stays). The pointer row advances its version on every change.
func (s *BotPlaybookService) change(ctx context.Context, tenant, actor, bot string, expected int64, fn func(r repository.BotPlaybookStore, current *types.Playbook, now time.Time) (string, map[string]any, *apperrors.Error)) (types.Playbook, *apperrors.Error) {
	if expected < 0 {
		return types.Playbook{}, apperrors.ErrBadRequest(ctx).SetDetail("expected_version must not be negative")
	}
	var result types.Playbook
	err := s.within(ctx, tenant, actor, bot, true, func(r repository.BotPlaybookStore) *apperrors.Error {
		current, err := r.Playbook(ctx, tenant, bot, true)
		if err != nil {
			return err
		}
		if current.Version != expected {
			return apperrors.ErrConflict(ctx, "bot playbook", "changed; refresh before retrying")
		}
		now := s.now()
		create := current.Version == 0
		if create {
			// The pointer row exists before any version row refers to it.
			current.Version, current.UpdatedBy, current.UpdatedAt = 1, actor, now
			if err := r.SavePlaybook(ctx, current, true); err != nil {
				return err
			}
		}
		action, details, err := fn(r, &current, now)
		if err != nil {
			return err
		}
		if action == "" {
			// Nothing changed (fn never reports this on a new playbook: its first change always writes a version).
			result = current
			return nil
		}
		if !create {
			current.Version++
			current.UpdatedBy, current.UpdatedAt = actor, now
			if err := r.SavePlaybook(ctx, current, false); err != nil {
				return err
			}
		}
		result = current
		details["version"] = current.Version
		// The audit records the change, never the playbook text.
		return r.Audit(ctx, tenant, actor, action, "bot_playbook", bot, details)
	})
	return result, err
}

// SaveDraft replaces the bot's draft with validated content (creating the draft when there is none). Saving content
// equal to the current draft keeps the version.
func (s *BotPlaybookService) SaveDraft(ctx context.Context, tenant, actor, bot string, input types.PlaybookDraftInput) (types.Playbook, *apperrors.Error) {
	content, problem := input.Content.Normalize()
	if problem != nil {
		return types.Playbook{}, apperrors.ErrBadRequest(ctx).SetDetail(problem.Error())
	}
	hash := content.Hash()
	return s.change(ctx, tenant, actor, bot, input.ExpectedVersion, func(r repository.BotPlaybookStore, current *types.Playbook, now time.Time) (string, map[string]any, *apperrors.Error) {
		// A reply_script rule names a script of this workspace; whether it is active is checked when the rule fires.
		missing, err := r.MissingScripts(ctx, tenant, content.ScriptIDs())
		if err != nil {
			return "", nil, err
		}
		if len(missing) > 0 {
			return "", nil, apperrors.ErrBadRequest(ctx).SetDetail("rules name a script that does not exist: " + strings.Join(missing, ", "))
		}
		if current.Draft != nil {
			if current.Draft.ContentHash == hash {
				return "", nil, nil
			}
			draft := *current.Draft
			draft.Content, draft.ContentHash, draft.UpdatedBy, draft.UpdatedAt = content, hash, actor, now
			if err := r.SaveDraft(ctx, draft); err != nil {
				return "", nil, err
			}
			current.Draft = &draft
			return "bot_playbook.draft_saved", map[string]any{"number": draft.Number, "content_hash": hash}, nil
		}
		number, err := r.NextVersionNumber(ctx, tenant, bot)
		if err != nil {
			return "", nil, err
		}
		draft := types.PlaybookVersion{ID: uuid.NewString(), TenantID: tenant, BotID: bot, Number: number, Content: content, ContentHash: hash,
			CreatedBy: actor, UpdatedBy: actor, CreatedAt: now, UpdatedAt: now}
		if err := r.InsertVersion(ctx, draft); err != nil {
			return "", nil, err
		}
		current.Draft = &draft
		return "bot_playbook.draft_saved", map[string]any{"number": number, "content_hash": hash}, nil
	})
}

// PublishDraft makes the draft the bot's published version; the next conversation turn the bot answers uses it.
func (s *BotPlaybookService) PublishDraft(ctx context.Context, tenant, actor, bot string, expected int64) (types.Playbook, *apperrors.Error) {
	return s.change(ctx, tenant, actor, bot, expected, func(r repository.BotPlaybookStore, current *types.Playbook, now time.Time) (string, map[string]any, *apperrors.Error) {
		if current.Draft == nil {
			return "", nil, apperrors.ErrBadRequest(ctx).SetDetail("the bot has no draft to publish")
		}
		draft := *current.Draft
		// While the bot sends AI answers by itself, a new version must have passed the test cases first (owner
		// decision B7): the draft's content hash is the one the last passing run recorded.
		auto, err := r.AutoSendsAI(ctx, tenant, bot)
		if err != nil {
			return "", nil, err
		}
		if auto && current.TestsContentHash != draft.ContentHash {
			return "", nil, apperrors.ErrConflict(ctx, "playbook", "cannot be published while the bot sends AI answers by itself until this draft passes the bot's test cases: run the tests on the draft first")
		}
		draft.PublishedAt, draft.PublishedBy = &now, actor
		if err := r.PublishVersion(ctx, draft); err != nil {
			return "", nil, err
		}
		current.Active, current.Draft = &draft, nil
		return "bot_playbook.published", map[string]any{"number": draft.Number, "content_hash": draft.ContentHash}, nil
	})
}

// RestoreVersion copies a published version into the draft (a rollback still needs a publish).
func (s *BotPlaybookService) RestoreVersion(ctx context.Context, tenant, actor, bot, versionID string, expected int64) (types.Playbook, *apperrors.Error) {
	if _, err := uuid.Parse(versionID); err != nil {
		return types.Playbook{}, apperrors.ErrBadRequest(ctx).SetDetail("valid version ID required")
	}
	var restored *types.PlaybookVersion
	err := s.within(ctx, tenant, actor, bot, true, func(r repository.BotPlaybookStore) *apperrors.Error {
		version, err := r.Version(ctx, tenant, bot, versionID)
		restored = version
		return err
	})
	if err != nil {
		return types.Playbook{}, err
	}
	if restored.PublishedAt == nil {
		return types.Playbook{}, apperrors.ErrBadRequest(ctx).SetDetail("only a published version can be restored")
	}
	return s.SaveDraft(ctx, tenant, actor, bot, types.PlaybookDraftInput{Content: restored.Content, ExpectedVersion: expected})
}

// Presets returns Hexta's starting playbooks to any active member.
func (s *BotPlaybookService) Presets() []types.PlaybookPreset { return types.PlaybookPresets }

// BotPlaybook is the bot runtime's read of a bot's published playbook (nil when it has none: the tenant AI
// instructions apply and no rules run). It is an internal read on behalf of the runtime, which already resolved the
// bot from the conversation's inbox.
func (s *BotPlaybookService) BotPlaybook(ctx context.Context, tenant, botAgent string) (*types.PlaybookContent, *apperrors.Error) {
	return s.store.PublishedPlaybook(ctx, tenant, botAgent)
}

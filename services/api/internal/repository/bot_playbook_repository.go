package repository

import (
	"context"
	stderrors "errors"
	"slices"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/playbook/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/agentmodel"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/playbookmodel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// BotPlaybookStore persists bot playbooks (tenant bot customization P1). Authorization stays in the service.
type BotPlaybookStore interface {
	WithinBotPlaybooks(context.Context, func(BotPlaybookStore) *apperrors.Error) *apperrors.Error
	Scope(ctx context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error)
	// MissingScripts returns the IDs among ids that name no script of the tenant (archived ones count as missing).
	MissingScripts(ctx context.Context, tenant string, ids []string) ([]string, *apperrors.Error)
	// BotBrain returns the bot's brain; a bot of another tenant (or none) is not found.
	BotBrain(ctx context.Context, tenant, bot string) (string, *apperrors.Error)
	// Playbook reads the bot's playbook with its published version and draft; the pointer row is locked when lock is
	// true. A bot without a playbook row has version 0 and no versions.
	Playbook(ctx context.Context, tenant, bot string, lock bool) (types.Playbook, *apperrors.Error)
	// SavePlaybook inserts the pointer row (create) or updates the row whose version is value.Version-1.
	SavePlaybook(ctx context.Context, value types.Playbook, create bool) *apperrors.Error
	// Version reads one version of the bot's playbook.
	Version(ctx context.Context, tenant, bot, id string) (*types.PlaybookVersion, *apperrors.Error)
	// NextVersionNumber is one more than the bot's highest version number.
	NextVersionNumber(ctx context.Context, tenant, bot string) (int64, *apperrors.Error)
	InsertVersion(ctx context.Context, value types.PlaybookVersion) *apperrors.Error
	// SaveDraft replaces the content of the bot's draft version (never a published one).
	SaveDraft(ctx context.Context, value types.PlaybookVersion) *apperrors.Error
	// PublishVersion marks the draft published.
	PublishVersion(ctx context.Context, value types.PlaybookVersion) *apperrors.Error
	Audit(ctx context.Context, tenant, actor, action, kind, id string, state any) *apperrors.Error
	// Test cases of the bot (P3). Update and delete use the case's optimistic version.
	TestCases(ctx context.Context, tenant, bot string) ([]types.BotTestCase, *apperrors.Error)
	TestCase(ctx context.Context, tenant, bot, id string) (*types.BotTestCase, *apperrors.Error)
	InsertTestCase(ctx context.Context, value types.BotTestCase) *apperrors.Error
	UpdateTestCase(ctx context.Context, value types.BotTestCase) *apperrors.Error
	DeleteTestCase(ctx context.Context, tenant, bot, id string, version int64) *apperrors.Error
	// RecordTests records the outcome of a test run on the playbook row without changing its version: a pass stores
	// the content hash, a failure clears it when it is the same hash. A bot without a playbook row has none to record.
	RecordTests(ctx context.Context, tenant, bot, hash string, passed bool, now time.Time) *apperrors.Error
	// CanConfigureBots reports whether the member holds a bot configure grant (the owner is checked from the scope).
	CanConfigureBots(ctx context.Context, tenant, user string) (bool, *apperrors.Error)
	ConfigureGrants(ctx context.Context, tenant string) ([]types.BotConfigureGrant, *apperrors.Error)
	// SetConfigureGrant adds or removes a member's grant; both are idempotent.
	SetConfigureGrant(ctx context.Context, tenant, user, grantedBy string, granted bool, now time.Time) *apperrors.Error
	// MemberIsActive reports whether the user is a member of the tenant.
	MemberIsActive(ctx context.Context, tenant, user string) (bool, *apperrors.Error)
	// AutoSendsAI reports whether the bot has an automatic AI answer opt-in on.
	AutoSendsAI(ctx context.Context, tenant, bot string) (bool, *apperrors.Error)
	// PublishedPlaybook is the bot runtime's read: the published content of the bot behind a bot agent, nil when the
	// bot has none.
	PublishedPlaybook(ctx context.Context, tenant, botAgent string) (*types.PlaybookContent, *apperrors.Error)
}

// BotPlaybookRepository stores bot playbooks.
type BotPlaybookRepository struct{ *SalesRepository }

func NewBotPlaybookRepository(db *gorm.DB) *BotPlaybookRepository {
	return &BotPlaybookRepository{NewSalesRepository(db)}
}

// playbookDBError never echoes driver details.
func playbookDBError(ctx context.Context) *apperrors.Error {
	return apperrors.ErrSystemError(ctx, "bot playbook persistence operation failed")
}

func playbookStale(ctx context.Context) *apperrors.Error {
	return apperrors.ErrConflict(ctx, "bot playbook", "changed; refresh before retrying")
}

func (r *BotPlaybookRepository) WithinBotPlaybooks(ctx context.Context, fn func(BotPlaybookStore) *apperrors.Error) *apperrors.Error {
	var failure *apperrors.Error
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if failure = fn(NewBotPlaybookRepository(tx)); failure != nil {
			return failure
		}
		return nil
	})
	if failure != nil {
		return failure
	}
	if err != nil {
		return playbookDBError(ctx)
	}
	return nil
}

func (r *BotPlaybookRepository) Scope(ctx context.Context, tenant, actor string) (types.MessagingScope, *apperrors.Error) {
	workspace, err := r.Tenant(ctx, tenant)
	if err != nil {
		return types.MessagingScope{}, err
	}
	member, err := r.Member(ctx, tenant, actor)
	if err != nil {
		return types.MessagingScope{}, err
	}
	return types.MessagingScope{Active: workspace.Status == model.TenantStatusActive, Member: member != nil, Owner: workspace.OwnerID == actor}, nil
}

func (r *BotPlaybookRepository) MissingScripts(ctx context.Context, tenant string, ids []string) ([]string, *apperrors.Error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var found []string
	if err := r.db.WithContext(ctx).Table("scripts").Where("tenant_id = ? AND id IN ? AND status <> ?", tenant, ids, "archived").
		Pluck("id", &found).Error; err != nil {
		return nil, playbookDBError(ctx)
	}
	var missing []string
	for _, id := range ids {
		if !slices.Contains(found, id) {
			missing = append(missing, id)
		}
	}
	return missing, nil
}

func (r *BotPlaybookRepository) BotBrain(ctx context.Context, tenant, bot string) (string, *apperrors.Error) {
	var brains []string
	if err := r.db.WithContext(ctx).Model(&agentmodel.Bot{}).Where("tenant_id = ? AND id = ?", tenant, bot).Pluck("brain", &brains).Error; err != nil {
		return "", playbookDBError(ctx)
	}
	if len(brains) == 0 {
		return "", apperrors.ErrNotFound(ctx, "bot", "not found")
	}
	return brains[0], nil
}

func (r *BotPlaybookRepository) Playbook(ctx context.Context, tenant, bot string, lock bool) (types.Playbook, *apperrors.Error) {
	result := types.Playbook{TenantID: tenant, BotID: bot}
	var row playbookmodel.Playbook
	q := r.db.WithContext(ctx).Where("tenant_id = ? AND bot_id = ?", tenant, bot)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := q.First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return result, nil
	}
	if err != nil {
		return types.Playbook{}, playbookDBError(ctx)
	}
	result.Version, result.UpdatedBy, result.UpdatedAt = row.Version, row.UpdatedBy, row.UpdatedAt
	result.TestsPassedAt = row.TestsPassedAt
	if row.TestsContentHash != nil {
		result.TestsContentHash = *row.TestsContentHash
	}
	var rows []playbookmodel.Version
	q = r.db.WithContext(ctx).Where("tenant_id = ? AND bot_id = ? AND published_at IS NULL", tenant, bot)
	if row.ActiveVersionID != nil {
		q = q.Or("tenant_id = ? AND bot_id = ? AND id = ?", tenant, bot, *row.ActiveVersionID)
	}
	if err := q.Find(&rows).Error; err != nil {
		return types.Playbook{}, playbookDBError(ctx)
	}
	for _, versionRow := range rows {
		version, err := persistencemap.Version(versionRow)
		if err != nil {
			return types.Playbook{}, playbookDBError(ctx)
		}
		if version.PublishedAt == nil {
			result.Draft = &version
		} else {
			result.Active = &version
		}
	}
	return result, nil
}

func (r *BotPlaybookRepository) SavePlaybook(ctx context.Context, value types.Playbook, create bool) *apperrors.Error {
	row := persistencemap.PlaybookRow(value)
	if create {
		// A concurrent first change inserts the row first: this one then affects nothing and is stale.
		result := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
		if result.Error != nil {
			return playbookDBError(ctx)
		}
		if result.RowsAffected != 1 {
			return playbookStale(ctx)
		}
		return nil
	}
	result := r.db.WithContext(ctx).Model(&playbookmodel.Playbook{}).
		Where("tenant_id = ? AND bot_id = ? AND version = ?", value.TenantID, value.BotID, value.Version-1).
		Updates(map[string]any{"active_version_id": row.ActiveVersionID, "version": row.Version, "updated_by": row.UpdatedBy, "updated_at": row.UpdatedAt})
	if result.Error != nil {
		return playbookDBError(ctx)
	}
	if result.RowsAffected != 1 {
		return playbookStale(ctx)
	}
	return nil
}

func (r *BotPlaybookRepository) Version(ctx context.Context, tenant, bot, id string) (*types.PlaybookVersion, *apperrors.Error) {
	var row playbookmodel.Version
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND bot_id = ? AND id = ?", tenant, bot, id).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.ErrNotFound(ctx, "playbook version", "not found")
	}
	if err != nil {
		return nil, playbookDBError(ctx)
	}
	value, mapErr := persistencemap.Version(row)
	if mapErr != nil {
		return nil, playbookDBError(ctx)
	}
	return &value, nil
}

func (r *BotPlaybookRepository) NextVersionNumber(ctx context.Context, tenant, bot string) (int64, *apperrors.Error) {
	var highest *int64
	if err := r.db.WithContext(ctx).Model(&playbookmodel.Version{}).Where("tenant_id = ? AND bot_id = ?", tenant, bot).
		Select("max(number)").Scan(&highest).Error; err != nil {
		return 0, playbookDBError(ctx)
	}
	if highest == nil {
		return 1, nil
	}
	return *highest + 1, nil
}

func (r *BotPlaybookRepository) InsertVersion(ctx context.Context, value types.PlaybookVersion) *apperrors.Error {
	row, err := persistencemap.VersionRow(value)
	if err != nil {
		return playbookDBError(ctx)
	}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return playbookDBError(ctx)
	}
	return nil
}

func (r *BotPlaybookRepository) SaveDraft(ctx context.Context, value types.PlaybookVersion) *apperrors.Error {
	row, err := persistencemap.VersionRow(value)
	if err != nil {
		return playbookDBError(ctx)
	}
	result := r.db.WithContext(ctx).Model(&playbookmodel.Version{}).
		Where("tenant_id = ? AND bot_id = ? AND id = ? AND published_at IS NULL", value.TenantID, value.BotID, value.ID).
		Updates(map[string]any{"content": row.Content, "content_hash": row.ContentHash, "updated_by": row.UpdatedBy, "updated_at": row.UpdatedAt})
	if result.Error != nil {
		return playbookDBError(ctx)
	}
	if result.RowsAffected != 1 {
		return playbookStale(ctx)
	}
	return nil
}

func (r *BotPlaybookRepository) PublishVersion(ctx context.Context, value types.PlaybookVersion) *apperrors.Error {
	if value.PublishedAt == nil || value.PublishedBy == "" {
		return playbookDBError(ctx)
	}
	result := r.db.WithContext(ctx).Model(&playbookmodel.Version{}).
		Where("tenant_id = ? AND bot_id = ? AND id = ? AND published_at IS NULL", value.TenantID, value.BotID, value.ID).
		Updates(map[string]any{"published_at": *value.PublishedAt, "published_by": value.PublishedBy})
	if result.Error != nil {
		return playbookDBError(ctx)
	}
	if result.RowsAffected != 1 {
		return playbookStale(ctx)
	}
	return nil
}

func (r *BotPlaybookRepository) TestCases(ctx context.Context, tenant, bot string) ([]types.BotTestCase, *apperrors.Error) {
	var rows []playbookmodel.TestCase
	if err := r.db.WithContext(ctx).Where("tenant_id = ? AND bot_id = ?", tenant, bot).Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, playbookDBError(ctx)
	}
	result := make([]types.BotTestCase, 0, len(rows))
	for _, row := range rows {
		value, err := persistencemap.TestCase(row)
		if err != nil {
			return nil, playbookDBError(ctx)
		}
		result = append(result, value)
	}
	return result, nil
}

func (r *BotPlaybookRepository) TestCase(ctx context.Context, tenant, bot, id string) (*types.BotTestCase, *apperrors.Error) {
	var row playbookmodel.TestCase
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND bot_id = ? AND id = ?", tenant, bot, id).First(&row).Error
	if stderrors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.ErrNotFound(ctx, "test case", "not found")
	}
	if err != nil {
		return nil, playbookDBError(ctx)
	}
	value, mapErr := persistencemap.TestCase(row)
	if mapErr != nil {
		return nil, playbookDBError(ctx)
	}
	return &value, nil
}

func (r *BotPlaybookRepository) InsertTestCase(ctx context.Context, value types.BotTestCase) *apperrors.Error {
	row, err := persistencemap.TestCaseRow(value)
	if err != nil {
		return playbookDBError(ctx)
	}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return playbookDBError(ctx)
	}
	return nil
}

func (r *BotPlaybookRepository) UpdateTestCase(ctx context.Context, value types.BotTestCase) *apperrors.Error {
	row, err := persistencemap.TestCaseRow(value)
	if err != nil {
		return playbookDBError(ctx)
	}
	result := r.db.WithContext(ctx).Model(&playbookmodel.TestCase{}).
		Where("tenant_id = ? AND bot_id = ? AND id = ? AND version = ?", value.TenantID, value.BotID, value.ID, value.Version-1).
		Updates(map[string]any{"name": row.Name, "content": row.Content, "version": row.Version, "updated_at": row.UpdatedAt})
	if result.Error != nil {
		return playbookDBError(ctx)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrConflict(ctx, "test case", "changed; refresh before retrying")
	}
	return nil
}

func (r *BotPlaybookRepository) DeleteTestCase(ctx context.Context, tenant, bot, id string, version int64) *apperrors.Error {
	result := r.db.WithContext(ctx).Where("tenant_id = ? AND bot_id = ? AND id = ? AND version = ?", tenant, bot, id, version).Delete(&playbookmodel.TestCase{})
	if result.Error != nil {
		return playbookDBError(ctx)
	}
	if result.RowsAffected != 1 {
		return apperrors.ErrConflict(ctx, "test case", "changed or already deleted; refresh before retrying")
	}
	return nil
}

func (r *BotPlaybookRepository) RecordTests(ctx context.Context, tenant, bot, hash string, passed bool, now time.Time) *apperrors.Error {
	q := r.db.WithContext(ctx).Model(&playbookmodel.Playbook{}).Where("tenant_id = ? AND bot_id = ?", tenant, bot)
	var err error
	if passed {
		err = q.Updates(map[string]any{"tests_content_hash": hash, "tests_passed_at": now}).Error
	} else {
		err = q.Where("tests_content_hash = ?", hash).Updates(map[string]any{"tests_content_hash": nil, "tests_passed_at": nil}).Error
	}
	if err != nil {
		return playbookDBError(ctx)
	}
	return nil
}

func (r *BotPlaybookRepository) CanConfigureBots(ctx context.Context, tenant, user string) (bool, *apperrors.Error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&playbookmodel.Grant{}).Where("tenant_id = ? AND user_id = ?", tenant, user).Count(&count).Error; err != nil {
		return false, playbookDBError(ctx)
	}
	return count > 0, nil
}

func (r *BotPlaybookRepository) ConfigureGrants(ctx context.Context, tenant string) ([]types.BotConfigureGrant, *apperrors.Error) {
	var rows []playbookmodel.Grant
	if err := r.db.WithContext(ctx).Where("tenant_id = ?", tenant).Order("created_at, user_id").Find(&rows).Error; err != nil {
		return nil, playbookDBError(ctx)
	}
	result := make([]types.BotConfigureGrant, 0, len(rows))
	for _, row := range rows {
		result = append(result, types.BotConfigureGrant{UserID: row.UserID, GrantedBy: row.GrantedBy, CreatedAt: row.CreatedAt})
	}
	return result, nil
}

func (r *BotPlaybookRepository) SetConfigureGrant(ctx context.Context, tenant, user, grantedBy string, granted bool, now time.Time) *apperrors.Error {
	if !granted {
		if err := r.db.WithContext(ctx).Where("tenant_id = ? AND user_id = ?", tenant, user).Delete(&playbookmodel.Grant{}).Error; err != nil {
			return playbookDBError(ctx)
		}
		return nil
	}
	row := playbookmodel.Grant{TenantID: tenant, UserID: user, GrantedBy: grantedBy, CreatedAt: now}
	if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return playbookDBError(ctx)
	}
	return nil
}

func (r *BotPlaybookRepository) MemberIsActive(ctx context.Context, tenant, user string) (bool, *apperrors.Error) {
	member, err := r.Member(ctx, tenant, user)
	if err != nil {
		return false, err
	}
	return member != nil, nil
}

func (r *BotPlaybookRepository) AutoSendsAI(ctx context.Context, tenant, bot string) (bool, *apperrors.Error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&agentmodel.Bot{}).Where("tenant_id = ? AND id = ? AND (auto_send_answers OR auto_send_written_answers)", tenant, bot).
		Count(&count).Error; err != nil {
		return false, playbookDBError(ctx)
	}
	return count > 0, nil
}

// publishedPlaybookSQL reads the published content of the bot behind a bot agent. Parameters: tenant, agent.
const publishedPlaybookSQL = `SELECT v.content FROM agents a
	JOIN bot_playbooks p ON p.tenant_id = a.tenant_id AND p.bot_id = a.bot_id
	JOIN bot_playbook_versions v ON v.tenant_id = p.tenant_id AND v.bot_id = p.bot_id AND v.id = p.active_version_id
	WHERE a.tenant_id = ? AND a.id = ?`

func (r *BotPlaybookRepository) PublishedPlaybook(ctx context.Context, tenant, botAgent string) (*types.PlaybookContent, *apperrors.Error) {
	var rows []playbookmodel.Version
	if err := r.db.WithContext(ctx).Raw(publishedPlaybookSQL, tenant, botAgent).Scan(&rows).Error; err != nil {
		return nil, playbookDBError(ctx)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	version, err := persistencemap.Version(rows[0])
	if err != nil {
		return nil, playbookDBError(ctx)
	}
	return &version.Content, nil
}

var _ BotPlaybookStore = (*BotPlaybookRepository)(nil)

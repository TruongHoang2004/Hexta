package repository

import (
	"context"
	"strings"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"gorm.io/gorm"
)

// PublishingDirectory is everything publishing reads from other bounded contexts (DDD plan phase 3): workspace
// standing and membership (core-platform), and the channel registry. Publishing code depends on this port only, so the
// monolith reads the shared API database (coreDirectory); the standalone service in services/publishing reads its own
// channel projection and asks core for workspace standing.
type PublishingDirectory interface {
	// Scope reports the actor's standing: active workspace, membership and whether they administer it.
	Scope(ctx context.Context, tenant, actor string) (active, member, admin bool, err *apperrors.Error)
	// CurrentMembers returns those of users that currently belong to the workspace.
	CurrentMembers(ctx context.Context, tenant string, users []string) ([]string, *apperrors.Error)
	// Channels lists connected channels of the platforms, ordered by name.
	Channels(ctx context.Context, tenant string, platforms []string) ([]types.PublishingChannel, *apperrors.Error)
	// KnownChannels counts how many of ids are channels of the tenant.
	KnownChannels(ctx context.Context, tenant string, ids []string) (int64, *apperrors.Error)
	// Target describes where a post to the channel goes.
	Target(ctx context.Context, tenant, channel string) (types.PublishTarget, *apperrors.Error)
	// Within returns the directory bound to a transaction, so a transaction-scoped repository reads consistently.
	Within(tx *gorm.DB) PublishingDirectory
}

// coreDirectory reads the core and conversation tables of the shared API database, as publishing did before it had a
// database of its own.
type coreDirectory struct{ sales *SalesRepository }

func newCoreDirectory(db *gorm.DB) PublishingDirectory { return coreDirectory{NewSalesRepository(db)} }

// NewCorePublishingDirectory is the monolith directory: other contexts are read from the shared database.
func NewCorePublishingDirectory(db *gorm.DB) PublishingDirectory { return newCoreDirectory(db) }

func (d coreDirectory) Within(tx *gorm.DB) PublishingDirectory { return newCoreDirectory(tx) }

func (d coreDirectory) Scope(ctx context.Context, tenant, actor string) (bool, bool, bool, *apperrors.Error) {
	workspace, err := d.sales.Tenant(ctx, tenant)
	if err != nil {
		return false, false, false, err
	}
	member, err := d.sales.Member(ctx, tenant, actor)
	if err != nil {
		return false, false, false, err
	}
	admin := member != nil && (workspace.OwnerID == actor || member.Role == model.RoleOwner || member.Role == model.RoleAdmin)
	return workspace.Status == model.TenantStatusActive, member != nil, admin, nil
}

func (d coreDirectory) CurrentMembers(ctx context.Context, tenant string, users []string) ([]string, *apperrors.Error) {
	if len(users) == 0 {
		return nil, nil
	}
	var known []string
	if err := d.sales.db.WithContext(ctx).Raw(`SELECT DISTINCT user_id FROM tenant_members WHERE tenant_id = ? AND user_id IN ?`, tenant, users).Scan(&known).Error; err != nil {
		return nil, publishingDBError(ctx, err)
	}
	return known, nil
}

func (d coreDirectory) Channels(ctx context.Context, tenant string, platforms []string) ([]types.PublishingChannel, *apperrors.Error) {
	var rows []struct{ ID, Platform, AccountName string }
	if err := d.sales.db.WithContext(ctx).Raw(`SELECT c.id, c.platform, c.account_name FROM channels c WHERE c.tenant_id = ? AND c.platform IN ?
		AND EXISTS(SELECT 1 FROM messaging_connections m WHERE m.tenant_id = c.tenant_id AND m.channel_id = c.id AND m.status <> 'disconnected')
		ORDER BY c.account_name, c.id`, tenant, platforms).Scan(&rows).Error; err != nil {
		return nil, publishingDBError(ctx, err)
	}
	result := make([]types.PublishingChannel, len(rows))
	for i, row := range rows {
		result[i] = types.PublishingChannel{ID: row.ID, Platform: row.Platform, Name: row.AccountName}
	}
	return result, nil
}

func (d coreDirectory) KnownChannels(ctx context.Context, tenant string, ids []string) (int64, *apperrors.Error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var known int64
	if err := d.sales.db.WithContext(ctx).Raw("SELECT count(*) FROM channels WHERE tenant_id = ? AND id IN ?", tenant, ids).Scan(&known).Error; err != nil {
		return 0, publishingDBError(ctx, err)
	}
	return known, nil
}

func (d coreDirectory) Target(ctx context.Context, tenant, channel string) (types.PublishTarget, *apperrors.Error) {
	var row struct{ TenantStatus, Platform, AccountID, GrantedScopes, Connection string }
	if err := d.sales.db.WithContext(ctx).Raw(`SELECT t.status AS tenant_status, c.platform, c.account_id, c.granted_scopes, COALESCE(m.status,'') AS connection
		FROM channels c JOIN tenants t ON t.id=c.tenant_id
		LEFT JOIN messaging_connections m ON m.tenant_id=c.tenant_id AND m.channel_id=c.id AND m.status<>'disconnected'
		WHERE c.tenant_id=? AND c.id=? LIMIT 1`, tenant, channel).Scan(&row).Error; err != nil {
		return types.PublishTarget{}, postDBError(ctx)
	}
	return types.PublishTarget{TenantActive: row.TenantStatus == string(model.TenantStatusActive), Platform: row.Platform, AccountID: row.AccountID,
		Connection: row.Connection, Scopes: strings.Split(row.GrantedScopes, ",")}, nil
}

// Audit records a publishing action in the core audit log (the standalone publishing service keeps its own).
func (r *PublishingGroupRepository) Audit(ctx context.Context, tenant, actor, action, kind, id string, state any) *apperrors.Error {
	return NewSalesRepository(r.db).Audit(ctx, tenant, actor, action, kind, id, state)
}

// CoreWorkspaceDirectory answers workspace standing and membership from the core tables; the core API serves it to
// the publishing service over its internal endpoints.
type CoreWorkspaceDirectory struct{ core coreDirectory }

func NewCoreWorkspaceDirectory(db *gorm.DB) *CoreWorkspaceDirectory {
	return &CoreWorkspaceDirectory{core: coreDirectory{NewSalesRepository(db)}}
}

func (d *CoreWorkspaceDirectory) Scope(ctx context.Context, tenant, actor string) (bool, bool, bool, *apperrors.Error) {
	return d.core.Scope(ctx, tenant, actor)
}

func (d *CoreWorkspaceDirectory) CurrentMembers(ctx context.Context, tenant string, users []string) ([]string, *apperrors.Error) {
	return d.core.CurrentMembers(ctx, tenant, users)
}

// TenantActive reports whether the workspace exists and is active; an unknown workspace is not active.
func (d *CoreWorkspaceDirectory) TenantActive(ctx context.Context, tenant string) (bool, *apperrors.Error) {
	var status []string
	if err := d.core.sales.db.WithContext(ctx).Raw(`SELECT status FROM tenants WHERE id = ?`, tenant).Scan(&status).Error; err != nil {
		return false, publishingDBError(ctx, err)
	}
	return len(status) == 1 && status[0] == string(model.TenantStatusActive), nil
}

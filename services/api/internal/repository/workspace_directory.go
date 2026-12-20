package repository

import (
	"context"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"gorm.io/gorm"
)

// CoreWorkspaceDirectory answers workspace standing and membership from the core tables; the core API serves it to
// other services (the bot runtime) over its internal endpoints.
type CoreWorkspaceDirectory struct{ sales *SalesRepository }

func NewCoreWorkspaceDirectory(db *gorm.DB) *CoreWorkspaceDirectory {
	return &CoreWorkspaceDirectory{sales: NewSalesRepository(db)}
}

// Scope reports the actor's standing: active workspace, membership and whether they administer it.
func (d *CoreWorkspaceDirectory) Scope(ctx context.Context, tenant, actor string) (bool, bool, bool, *apperrors.Error) {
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

// CurrentMembers returns those of users that currently belong to the workspace.
func (d *CoreWorkspaceDirectory) CurrentMembers(ctx context.Context, tenant string, users []string) ([]string, *apperrors.Error) {
	if len(users) == 0 {
		return nil, nil
	}
	var known []string
	if err := d.sales.db.WithContext(ctx).Raw(`SELECT DISTINCT user_id FROM tenant_members WHERE tenant_id = ? AND user_id IN ?`, tenant, users).Scan(&known).Error; err != nil {
		return nil, workspaceDirectoryDBError(ctx)
	}
	return known, nil
}

// TenantActive reports whether the workspace exists and is active; an unknown workspace is not active.
func (d *CoreWorkspaceDirectory) TenantActive(ctx context.Context, tenant string) (bool, *apperrors.Error) {
	var status []string
	if err := d.sales.db.WithContext(ctx).Raw(`SELECT status FROM tenants WHERE id = ?`, tenant).Scan(&status).Error; err != nil {
		return false, workspaceDirectoryDBError(ctx)
	}
	return len(status) == 1 && status[0] == string(model.TenantStatusActive), nil
}

func workspaceDirectoryDBError(ctx context.Context) *apperrors.Error {
	return apperrors.ErrSystemError(ctx, "workspace directory read failed")
}

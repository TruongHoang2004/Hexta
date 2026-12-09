package repository

import (
	"context"
	stderrors "errors"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/publishing/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/publishingmodel"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// PublishingGroupStore persists channel groups. Authorization stays in the service.
type PublishingGroupStore interface {
	WithinPublishing(context.Context, func(PublishingGroupStore) *apperrors.Error) *apperrors.Error
	// PublishingScope reports the actor's standing: active tenant, membership and whether they administer it.
	PublishingScope(ctx context.Context, tenant, actor string) (active, member, admin bool, err *apperrors.Error)
	// Groups lists every group with its channels and current tenant members only.
	Groups(ctx context.Context, tenant string) ([]types.PublishingGroup, *apperrors.Error)
	// Channels lists channels of the given platforms that still have a connection.
	Channels(ctx context.Context, tenant string, platforms []string) ([]types.PublishingChannel, *apperrors.Error)
	// LockGroups serializes group changes per tenant for the rest of the transaction.
	LockGroups(ctx context.Context, tenant string) *apperrors.Error
	// InvalidReference reports a channel or user that does not belong to the tenant.
	InvalidReference(ctx context.Context, tenant string, channels, users []string) (bool, *apperrors.Error)
	// SaveGroup inserts (version 1) or updates a group still at value.Version-1, replacing its channels and members.
	SaveGroup(ctx context.Context, value types.PublishingGroup) *apperrors.Error
	DeleteGroup(ctx context.Context, tenant, id string, version int64) *apperrors.Error
	Audit(ctx context.Context, tenant, actor, action, kind, id string, state any) *apperrors.Error
}

type PublishingGroupRepository struct{ *SalesRepository }

func NewPublishingGroupRepository(db *gorm.DB) *PublishingGroupRepository {
	return &PublishingGroupRepository{NewSalesRepository(db)}
}

func publishingDBError(ctx context.Context, err error) *apperrors.Error {
	var pg *pgconn.PgError
	if stderrors.As(err, &pg) && pg.Code == "23505" {
		return apperrors.ErrConflict(ctx, "channel group", "with this name already exists")
	}
	return apperrors.ErrSystemError(ctx, "publishing persistence operation failed")
}

func staleGroup(ctx context.Context) *apperrors.Error {
	return apperrors.ErrConflict(ctx, "channel group", "changed; refresh before retrying")
}

func (r *PublishingGroupRepository) WithinPublishing(ctx context.Context, fn func(PublishingGroupStore) *apperrors.Error) *apperrors.Error {
	var failure *apperrors.Error
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if failure = fn(NewPublishingGroupRepository(tx)); failure != nil {
			return failure
		}
		return nil
	})
	if failure != nil {
		return failure
	}
	if err != nil {
		return publishingDBError(ctx, err)
	}
	return nil
}

func (r *PublishingGroupRepository) PublishingScope(ctx context.Context, tenant, actor string) (bool, bool, bool, *apperrors.Error) {
	workspace, err := r.Tenant(ctx, tenant)
	if err != nil {
		return false, false, false, err
	}
	member, err := r.Member(ctx, tenant, actor)
	if err != nil {
		return false, false, false, err
	}
	admin := member != nil && (workspace.OwnerID == actor || member.Role == model.RoleOwner || member.Role == model.RoleAdmin)
	return workspace.Status == model.TenantStatusActive, member != nil, admin, nil
}

func (r *PublishingGroupRepository) Groups(ctx context.Context, tenant string) ([]types.PublishingGroup, *apperrors.Error) {
	db := r.db.WithContext(ctx)
	var rows []publishingmodel.Group
	var channels []publishingmodel.GroupChannel
	var members []publishingmodel.GroupMember
	if err := db.Where("tenant_id = ?", tenant).Order("name_key, id").Find(&rows).Error; err != nil {
		return nil, publishingDBError(ctx, err)
	}
	if err := db.Where("tenant_id = ?", tenant).Order("channel_id").Find(&channels).Error; err != nil {
		return nil, publishingDBError(ctx, err)
	}
	// Someone removed from the tenant keeps no group role, even if they are invited back later under a new membership.
	if err := db.Raw(`SELECT g.* FROM publishing_group_members g JOIN tenant_members t ON t.tenant_id = g.tenant_id AND t.user_id = g.user_id
		WHERE g.tenant_id = ? ORDER BY g.user_id`, tenant).Scan(&members).Error; err != nil {
		return nil, publishingDBError(ctx, err)
	}
	result := make([]types.PublishingGroup, len(rows))
	index := map[string]int{}
	for i, row := range rows {
		result[i], index[row.ID] = persistencemap.Group(row), i
	}
	for _, c := range channels {
		if i, ok := index[c.GroupID]; ok {
			result[i].ChannelIDs = append(result[i].ChannelIDs, c.ChannelID)
		}
	}
	for _, m := range members {
		if i, ok := index[m.GroupID]; ok {
			result[i].Members = append(result[i].Members, types.PublishingGroupMember{UserID: m.UserID, Role: m.Role})
		}
	}
	return result, nil
}

func (r *PublishingGroupRepository) Channels(ctx context.Context, tenant string, platforms []string) ([]types.PublishingChannel, *apperrors.Error) {
	var rows []struct{ ID, Platform, AccountName string }
	if err := r.db.WithContext(ctx).Raw(`SELECT c.id, c.platform, c.account_name FROM channels c WHERE c.tenant_id = ? AND c.platform IN ?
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

func (r *PublishingGroupRepository) LockGroups(ctx context.Context, tenant string) *apperrors.Error {
	if err := r.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended('publishing_groups:' || ?, 0))", tenant).Error; err != nil {
		return publishingDBError(ctx, err)
	}
	return nil
}

func (r *PublishingGroupRepository) InvalidReference(ctx context.Context, tenant string, channels, users []string) (bool, *apperrors.Error) {
	var known int64
	if len(channels) > 0 {
		if err := r.db.WithContext(ctx).Raw("SELECT count(*) FROM channels WHERE tenant_id = ? AND id IN ?", tenant, channels).Scan(&known).Error; err != nil {
			return false, publishingDBError(ctx, err)
		}
		if known != int64(len(channels)) {
			return true, nil
		}
	}
	if len(users) > 0 {
		if err := r.db.WithContext(ctx).Raw("SELECT count(DISTINCT user_id) FROM tenant_members WHERE tenant_id = ? AND user_id IN ?", tenant, users).Scan(&known).Error; err != nil {
			return false, publishingDBError(ctx, err)
		}
		if known != int64(len(users)) {
			return true, nil
		}
	}
	return false, nil
}

func (r *PublishingGroupRepository) SaveGroup(ctx context.Context, value types.PublishingGroup) *apperrors.Error {
	db := r.db.WithContext(ctx)
	row := persistencemap.GroupRow(value)
	if value.Version == 1 {
		if err := db.Create(&row).Error; err != nil {
			return publishingDBError(ctx, err)
		}
	} else {
		result := db.Model(&publishingmodel.Group{}).Where("tenant_id = ? AND id = ? AND version = ?", value.TenantID, value.ID, value.Version-1).
			Select("name", "name_key", "require_approval", "version", "updated_at").Updates(&row)
		if result.Error != nil {
			return publishingDBError(ctx, result.Error)
		}
		if result.RowsAffected != 1 {
			return staleGroup(ctx)
		}
	}
	for _, table := range []any{&publishingmodel.GroupChannel{}, &publishingmodel.GroupMember{}} {
		if err := db.Where("tenant_id = ? AND group_id = ?", value.TenantID, value.ID).Delete(table).Error; err != nil {
			return publishingDBError(ctx, err)
		}
	}
	for _, channel := range value.ChannelIDs {
		if err := db.Create(&publishingmodel.GroupChannel{TenantID: value.TenantID, GroupID: value.ID, ChannelID: channel}).Error; err != nil {
			return publishingDBError(ctx, err)
		}
	}
	for _, m := range value.Members {
		if err := db.Create(&publishingmodel.GroupMember{TenantID: value.TenantID, GroupID: value.ID, UserID: m.UserID, Role: m.Role}).Error; err != nil {
			return publishingDBError(ctx, err)
		}
	}
	return nil
}

func (r *PublishingGroupRepository) DeleteGroup(ctx context.Context, tenant, id string, version int64) *apperrors.Error {
	result := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ? AND version = ?", tenant, id, version).Delete(&publishingmodel.Group{})
	if result.Error != nil {
		return publishingDBError(ctx, result.Error)
	}
	if result.RowsAffected != 1 {
		return staleGroup(ctx)
	}
	return nil
}

var _ PublishingGroupStore = (*PublishingGroupRepository)(nil)

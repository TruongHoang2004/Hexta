package repository

import (
	"context"
	stderrors "errors"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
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

type PublishingGroupRepository struct {
	*SalesRepository
	dir PublishingDirectory
}

// NewPublishingGroupRepository serves the monolith: workspace, membership and channels come from the shared database.
func NewPublishingGroupRepository(db *gorm.DB) *PublishingGroupRepository {
	return &PublishingGroupRepository{SalesRepository: NewSalesRepository(db), dir: newCoreDirectory(db)}
}

// NewPublishingGroupRepositoryWith reads other contexts through dir, as the standalone publishing service does.
func NewPublishingGroupRepositoryWith(db *gorm.DB, dir PublishingDirectory) *PublishingGroupRepository {
	return &PublishingGroupRepository{SalesRepository: NewSalesRepository(db), dir: dir}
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
		if failure = fn(NewPublishingGroupRepositoryWith(tx, r.dir.Within(tx))); failure != nil {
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
	return r.dir.Scope(ctx, tenant, actor)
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
	if err := db.Where("tenant_id = ?", tenant).Order("user_id").Find(&members).Error; err != nil {
		return nil, publishingDBError(ctx, err)
	}
	// Someone removed from the tenant keeps no group role, even if they are invited back later under a new membership.
	members, scopeErr := r.currentMembersOnly(ctx, tenant, members)
	if scopeErr != nil {
		return nil, scopeErr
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
	return r.dir.Channels(ctx, tenant, platforms)
}

// currentMembersOnly keeps the group members that still belong to the workspace.
func (r *PublishingGroupRepository) currentMembersOnly(ctx context.Context, tenant string, members []publishingmodel.GroupMember) ([]publishingmodel.GroupMember, *apperrors.Error) {
	users := make([]string, 0, len(members))
	for _, m := range members {
		users = append(users, m.UserID)
	}
	current, err := r.dir.CurrentMembers(ctx, tenant, users)
	if err != nil {
		return nil, err
	}
	still := make(map[string]bool, len(current))
	for _, u := range current {
		still[u] = true
	}
	kept := members[:0]
	for _, m := range members {
		if still[m.UserID] {
			kept = append(kept, m)
		}
	}
	return kept, nil
}

func (r *PublishingGroupRepository) LockGroups(ctx context.Context, tenant string) *apperrors.Error {
	if err := r.db.WithContext(ctx).Exec("SELECT pg_advisory_xact_lock(hashtextextended('publishing_groups:' || ?, 0))", tenant).Error; err != nil {
		return publishingDBError(ctx, err)
	}
	return nil
}

func (r *PublishingGroupRepository) InvalidReference(ctx context.Context, tenant string, channels, users []string) (bool, *apperrors.Error) {
	if len(channels) > 0 {
		known, err := r.dir.KnownChannels(ctx, tenant, channels)
		if err != nil {
			return false, err
		}
		if known != int64(len(channels)) {
			return true, nil
		}
	}
	if len(users) > 0 {
		current, err := r.dir.CurrentMembers(ctx, tenant, users)
		if err != nil {
			return false, err
		}
		if int64(len(current)) != int64(len(users)) {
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

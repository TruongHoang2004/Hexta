package repository

import (
	"context"
	"encoding/json"
	"strings"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// PublishingDirectory is everything publishing reads from other bounded contexts (DDD plan phase 3): workspace
// standing and membership (core-platform), and the channel registry. Publishing code depends on this port only, so the
// same services run against the shared API database (coreDirectory) or against hexta_publishing (refsDirectory).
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

// WorkspaceDirectory is what the publishing service asks core-platform for: workspace standing and membership. In
// production it is the internal HTTP client with a short cache (design 2026-12-10, section 1).
type WorkspaceDirectory interface {
	Scope(ctx context.Context, tenant, actor string) (active, member, admin bool, err *apperrors.Error)
	CurrentMembers(ctx context.Context, tenant string, users []string) ([]string, *apperrors.Error)
	TenantActive(ctx context.Context, tenant string) (bool, *apperrors.Error)
}

// refsDirectory serves channels from the local publishing_channel_refs projection of hexta_publishing and delegates
// workspace standing and membership to core-platform.
type refsDirectory struct {
	db        *gorm.DB
	workspace WorkspaceDirectory
}

// NewRefsPublishingDirectory builds the directory of the standalone publishing service.
func NewRefsPublishingDirectory(db *gorm.DB, workspace WorkspaceDirectory) PublishingDirectory {
	return refsDirectory{db: db, workspace: workspace}
}

func (d refsDirectory) Within(tx *gorm.DB) PublishingDirectory {
	return refsDirectory{db: tx, workspace: d.workspace}
}

func (d refsDirectory) Scope(ctx context.Context, tenant, actor string) (bool, bool, bool, *apperrors.Error) {
	return d.workspace.Scope(ctx, tenant, actor)
}

func (d refsDirectory) CurrentMembers(ctx context.Context, tenant string, users []string) ([]string, *apperrors.Error) {
	return d.workspace.CurrentMembers(ctx, tenant, users)
}

func (d refsDirectory) Channels(ctx context.Context, tenant string, platforms []string) ([]types.PublishingChannel, *apperrors.Error) {
	var rows []struct{ ChannelID, Platform, AccountName string }
	if err := d.db.WithContext(ctx).Raw(`SELECT channel_id, platform, account_name FROM publishing_channel_refs
		WHERE tenant_id = ? AND platform IN ? AND active ORDER BY account_name, channel_id`, tenant, platforms).Scan(&rows).Error; err != nil {
		return nil, publishingDBError(ctx, err)
	}
	result := make([]types.PublishingChannel, len(rows))
	for i, row := range rows {
		result[i] = types.PublishingChannel{ID: row.ChannelID, Platform: row.Platform, Name: row.AccountName}
	}
	return result, nil
}

func (d refsDirectory) KnownChannels(ctx context.Context, tenant string, ids []string) (int64, *apperrors.Error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var known int64
	if err := d.db.WithContext(ctx).Raw("SELECT count(*) FROM publishing_channel_refs WHERE tenant_id = ? AND channel_id IN ?", tenant, ids).Scan(&known).Error; err != nil {
		return 0, publishingDBError(ctx, err)
	}
	return known, nil
}

func (d refsDirectory) Target(ctx context.Context, tenant, channel string) (types.PublishTarget, *apperrors.Error) {
	var rows []struct {
		Platform, AccountID, GrantedScopes, ConnectionStatus string
		Active                                               bool
	}
	if err := d.db.WithContext(ctx).Raw(`SELECT platform, account_id, granted_scopes, active, connection_status FROM publishing_channel_refs WHERE tenant_id = ? AND channel_id = ?`, tenant, channel).Scan(&rows).Error; err != nil {
		return types.PublishTarget{}, postDBError(ctx)
	}
	if len(rows) == 0 {
		return types.PublishTarget{}, nil
	}
	active, err := d.workspace.TenantActive(ctx, tenant)
	if err != nil {
		return types.PublishTarget{}, err
	}
	target := types.PublishTarget{TenantActive: active, Platform: rows[0].Platform, AccountID: rows[0].AccountID, Scopes: strings.Split(rows[0].GrantedScopes, ",")}
	if rows[0].Active {
		target.Connection = rows[0].ConnectionStatus
	}
	return target, nil
}

// Audit records a publishing action in the service's own publishing_audit_logs table.
func (r *PublishingGroupRepository) Audit(ctx context.Context, tenant, actor, action, kind, id string, state any) *apperrors.Error {
	data, err := json.Marshal(state)
	if err != nil {
		return apperrors.ErrSystemError(ctx, "could not encode audit state")
	}
	if err := r.db.WithContext(ctx).Exec(`INSERT INTO publishing_audit_logs (id, tenant_id, user_id, action, entity_type, entity_id, after_state)
		VALUES (?, ?, ?, ?, ?, ?, ?::jsonb)`, uuid.NewString(), tenant, actor, action, kind, id, string(data)).Error; err != nil {
		return publishingDBError(ctx, err)
	}
	return nil
}

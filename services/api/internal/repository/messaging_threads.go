package repository

import (
	"context"
	"database/sql"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/persistencemap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/agentmodel"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
	"gorm.io/gorm/clause"
)

// Threads keyed by customer and agent (EPIC-013 R4, design sections 4.3 and 5). A customer (external_key: connection
// and customer, or a simulator key) has one thread per agent that ever served them, and at most one of them is
// engaged (not idle). The inbound routing rule itself lives in the service (routeInbound); this file only locks,
// reads and inserts.

// CustomerThreads locks and returns every thread of one customer, oldest first. Ingress holds the connection row's
// share lock, and every writer of a thread locks its row, so the caller decides where a message goes on rows nobody
// else can change.
func (r *MessagingRepository) CustomerThreads(ctx context.Context, tenant, externalKey string) ([]types.MessagingThread, *apperrors.Error) {
	rows := []messagingmodel.Thread{}
	if err := r.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("tenant_id = ? AND external_key = ?", tenant, externalKey).Order("id").Find(&rows).Error; err != nil {
		return nil, salesDBError(ctx, err)
	}
	result := make([]types.MessagingThread, len(rows))
	for i, row := range rows {
		result[i] = persistencemap.Thread(row)
	}
	return result, nil
}

// InsertThread creates the thread of a customer and an agent unless it exists (two first messages of one customer
// race on the key; the loser waits for the winner's commit and inserts nothing). A new thread is idle at version 1.
func (r *MessagingRepository) InsertThread(ctx context.Context, value types.MessagingThread) *apperrors.Error {
	row := persistencemap.ThreadRow(value)
	if err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "external_key"}, {Name: "agent_id"}}, DoNothing: true}).Create(&row).Error; err != nil {
		return salesDBError(ctx, err)
	}
	return nil
}

// ConnectionAgentID returns the agent a connection routes to: its connection_agents row, else the tenant's default
// agent (also for a simulator thread, which has no connection: pass ""). A tenant without a default agent gets its
// agent defaults first (E10), so a thread always has an agent. Ingress calls it under the connection row's share
// lock, which a change of the connection's agent takes exclusively.
func (r *MessagingRepository) ConnectionAgentID(ctx context.Context, tenant, connection string) (string, *apperrors.Error) {
	read := func() (string, error) {
		// NullString, not *string: GORM scans a slice of pointers into the pointed-to type, which rejects NULL.
		var ids []sql.NullString
		err := r.db.WithContext(ctx).Raw(`SELECT COALESCE(
			(SELECT ca.agent_id FROM connection_agents ca WHERE ca.tenant_id = ? AND ca.connection_id::text = ?), `+defaultAgentIDSQL+`)::text`,
			tenant, connection, tenant).Scan(&ids).Error
		if err != nil || len(ids) == 0 || !ids[0].Valid {
			return "", err
		}
		return ids[0].String, nil
	}
	id, err := read()
	if err != nil {
		return "", salesDBError(ctx, err)
	}
	if id != "" {
		return id, nil
	}
	if _, err := newAgentSync(ctx, r.db).ensureDefaults(tenant); err != nil {
		return "", salesDBError(ctx, err)
	}
	if id, err = read(); err != nil {
		return "", salesDBError(ctx, err)
	}
	if id == "" {
		return "", apperrors.ErrSystemError(ctx, "the workspace has no default agent")
	}
	return id, nil
}

// TeamMember reports whether the user is in the team and is a current member of the tenant: team membership is
// evaluated at action time against tenant membership, so a removed member's team rows are inert (design 4.6).
func (r *MessagingRepository) TeamMember(ctx context.Context, tenant, team, member string) (bool, *apperrors.Error) {
	if team == "" || member == "" {
		return false, nil
	}
	var count int64
	if err := r.db.WithContext(ctx).Model(&agentmodel.TeamMember{}).
		Where("tenant_id = ? AND team_id = ? AND member_id = ?", tenant, team, member).
		Where("EXISTS (SELECT 1 FROM tenant_members m WHERE m.tenant_id = team_members.tenant_id AND m.user_id = team_members.member_id)").
		Count(&count).Error; err != nil {
		return false, salesDBError(ctx, err)
	}
	return count == 1, nil
}

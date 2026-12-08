// Package persistencemap converts publishing rows to core values.
package persistencemap

import (
	"strings"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/publishingmodel"
)

func Group(row publishingmodel.Group) types.PublishingGroup {
	return types.PublishingGroup{ID: row.ID, TenantID: row.TenantID, Name: row.Name, RequireApproval: row.RequireApproval, Version: row.Version,
		ChannelIDs: []string{}, Members: []types.PublishingGroupMember{}, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// GroupRow stores the group itself; the name key makes names unique per tenant regardless of case.
func GroupRow(value types.PublishingGroup) publishingmodel.Group {
	return publishingmodel.Group{ID: value.ID, TenantID: value.TenantID, Name: value.Name, NameKey: strings.ToLower(value.Name),
		RequireApproval: value.RequireApproval, Version: value.Version, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

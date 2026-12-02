// Package persistencemap converts quick reply rows to core values and back.
package persistencemap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/quickreplymodel"
)

func QuickReply(row quickreplymodel.QuickReply) types.QuickReply {
	return types.QuickReply{ID: row.ID, TenantID: row.TenantID, Title: row.Title, Body: row.Body, Version: row.Version,
		CreatedBy: row.CreatedBy, UpdatedBy: row.UpdatedBy, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// QuickReplyRow maps a quick reply; title_key is derived from the title so the stored key always matches it.
func QuickReplyRow(value types.QuickReply) quickreplymodel.QuickReply {
	return quickreplymodel.QuickReply{ID: value.ID, TenantID: value.TenantID, Title: value.Title, TitleKey: types.QuickReplyTitleKey(value.Title),
		Body: value.Body, Version: value.Version, CreatedBy: value.CreatedBy, UpdatedBy: value.UpdatedBy, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

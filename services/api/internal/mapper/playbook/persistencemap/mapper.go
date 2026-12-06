// Package persistencemap converts bot playbook rows to core values and back.
package persistencemap

import (
	"encoding/json"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/playbookmodel"
)

// Version maps a version row; content that no longer decodes is an error (stored content is always validated).
func Version(row playbookmodel.Version) (types.PlaybookVersion, error) {
	var content types.PlaybookContent
	if err := json.Unmarshal(row.Content, &content); err != nil {
		return types.PlaybookVersion{}, err
	}
	value := types.PlaybookVersion{ID: row.ID, TenantID: row.TenantID, BotID: row.BotID, Number: row.Number, Content: content,
		ContentHash: row.ContentHash, CreatedBy: row.CreatedBy, UpdatedBy: row.UpdatedBy, CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt, PublishedAt: row.PublishedAt}
	if row.PublishedBy != nil {
		value.PublishedBy = *row.PublishedBy
	}
	return value, nil
}

// VersionRow maps a version to its row.
func VersionRow(value types.PlaybookVersion) (playbookmodel.Version, error) {
	content, err := json.Marshal(value.Content)
	if err != nil {
		return playbookmodel.Version{}, err
	}
	row := playbookmodel.Version{ID: value.ID, TenantID: value.TenantID, BotID: value.BotID, Number: value.Number, Content: content,
		ContentHash: value.ContentHash, CreatedBy: value.CreatedBy, UpdatedBy: value.UpdatedBy, CreatedAt: value.CreatedAt,
		UpdatedAt: value.UpdatedAt, PublishedAt: value.PublishedAt}
	if value.PublishedBy != "" {
		by := value.PublishedBy
		row.PublishedBy = &by
	}
	return row, nil
}

// PlaybookRow maps the playbook's pointer row (created_at is only written on insert).
func PlaybookRow(value types.Playbook) playbookmodel.Playbook {
	row := playbookmodel.Playbook{TenantID: value.TenantID, BotID: value.BotID, Version: value.Version, UpdatedBy: value.UpdatedBy,
		CreatedAt: value.UpdatedAt, UpdatedAt: value.UpdatedAt}
	if value.Active != nil {
		id := value.Active.ID
		row.ActiveVersionID = &id
	}
	return row
}

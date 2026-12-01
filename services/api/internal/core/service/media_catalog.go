package service

import (
	"context"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

// MediaCatalog reads and deletes objects owned by the media service. The caller has already authorized the tenant;
// implementations bound every call and return sanitized errors. Unknown ids and other tenants' ids are absent from
// the result.
type MediaCatalog interface {
	Media(ctx context.Context, tenant string, ids, variants []string) (map[string]types.MediaView, error)
	Delete(ctx context.Context, tenant string, ids []string) error
}

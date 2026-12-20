package service

import (
	"context"
	"errors"
	"net/http"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
)

// ChannelSettings are the switches of the Meta integration that publishing honours.
type ChannelSettings struct {
	// PublishingEnabled turns publishing on (META_PUBLISHING_ENABLED).
	PublishingEnabled bool
}

func mediaUnavailable(ctx context.Context) *apperrors.Error {
	return apperrors.ErrSystemError(ctx, "media service is unavailable").SetHTTPStatus(http.StatusServiceUnavailable)
}

// mediaError maps a media catalog failure to the API error a caller can act on.
func mediaError(ctx context.Context, err error) *apperrors.Error {
	switch {
	case errors.Is(err, types.ErrMediaTooLarge):
		return apperrors.ErrBadRequest(ctx).SetDetail("attachment is over the size limit for its kind").SetHTTPStatus(http.StatusRequestEntityTooLarge)
	case errors.Is(err, types.ErrMediaNotFound):
		return apperrors.ErrNotFound(ctx, "attachment", "not found")
	case errors.Is(err, types.ErrMediaPrecondition):
		return apperrors.ErrConflict(ctx, "attachment", "is not ready to complete; upload the file first")
	}
	return mediaUnavailable(ctx)
}

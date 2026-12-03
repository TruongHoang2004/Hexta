// Package httpmap converts the tenant's AI instructions to HTTP DTOs.
package httpmap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
)

// Instructions maps the instructions; updated_at is null until the owner first saves them.
func Instructions(value types.AIInstructions) dto.AIInstructionsResponse {
	result := dto.AIInstructionsResponse{Instructions: value.Instructions, Version: value.Version}
	if !value.UpdatedAt.IsZero() {
		updated := value.UpdatedAt
		result.UpdatedAt = &updated
	}
	return result
}

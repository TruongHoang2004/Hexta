// Package persistencemap converts the tenant's AI instructions row to core values and back.
package persistencemap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/aiinstructionsmodel"
)

func Instructions(row aiinstructionsmodel.Instructions) types.AIInstructions {
	return types.AIInstructions{TenantID: row.TenantID, Instructions: row.Instructions, Version: row.Version, UpdatedBy: row.UpdatedBy, UpdatedAt: row.UpdatedAt}
}

func InstructionsRow(value types.AIInstructions) aiinstructionsmodel.Instructions {
	return aiinstructionsmodel.Instructions{TenantID: value.TenantID, Instructions: value.Instructions, Version: value.Version, UpdatedBy: value.UpdatedBy, UpdatedAt: value.UpdatedAt}
}

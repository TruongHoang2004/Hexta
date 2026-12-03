package router

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
)

// RegisterAIInstructionsRoutes mounts the tenant's AI instructions endpoints under the authenticated,
// tenant-member-checked group. Every active member reads; the service allows only the tenant owner to change them.
func RegisterAIInstructionsRoutes(params Params, instructions *controller.AIInstructionsController, auth *middleware.AuthMiddleware, tenants *middleware.TenantMiddleware) {
	account := params.Public.Group("", auth.RequireAuth())
	resources := tenantResources(account.Group("/tenants"), tenants)
	resources.GET("/settings/ai-instructions", instructions.GetAIInstructions)
	resources.PUT("/settings/ai-instructions", instructions.UpdateAIInstructions)
}

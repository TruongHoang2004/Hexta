package router

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
)

// RegisterAgentRoutes mounts the read-only agent, team and inbox endpoints under the authenticated,
// tenant-member-checked group; the service rechecks active membership.
func RegisterAgentRoutes(params Params, agents *controller.AgentController, auth *middleware.AuthMiddleware, tenants *middleware.TenantMiddleware) {
	account := params.Public.Group("", auth.RequireAuth())
	resources := tenantResources(account.Group("/tenants"), tenants)
	resources.GET("/agents", agents.ListAgents)
	resources.GET("/teams", agents.ListTeams)
	resources.GET("/inboxes", agents.ListInboxes)
}

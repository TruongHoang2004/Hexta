package router

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
)

// RegisterAgentRoutes mounts the agent, team and inbox endpoints under the authenticated, tenant-member-checked group;
// the services recheck active membership and, for the inbox routing rule change, tenant ownership.
func RegisterAgentRoutes(params Params, agents *controller.AgentController, auth *middleware.AuthMiddleware, tenants *middleware.TenantMiddleware) {
	account := params.Public.Group("", auth.RequireAuth())
	resources := tenantResources(account.Group("/tenants"), tenants)
	resources.GET("/agents", agents.ListAgents)
	resources.GET("/teams", agents.ListTeams)
	resources.POST("/teams", agents.CreateTeam)
	resources.PUT("/teams/:id", agents.UpdateTeam)
	resources.GET("/inboxes", agents.ListInboxes)
	resources.POST("/inboxes", agents.CreateInbox)
	resources.PUT("/inboxes/:id", agents.UpdateInbox)
	resources.PUT("/inboxes/:id/connections/:connectionID", agents.MoveConnection)
	resources.GET("/bots", agents.ListBots)
	resources.POST("/bots", agents.CreateBot)
	resources.PUT("/bots/:id", agents.UpdateBot)
}

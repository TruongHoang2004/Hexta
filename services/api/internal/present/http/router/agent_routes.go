package router

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
)

// RegisterAgentRoutes mounts the agent, team, bot and connection agent endpoints under the authenticated,
// tenant-member-checked group; the services recheck active membership and, for settings changes, tenant ownership.
func RegisterAgentRoutes(params Params, agents *controller.AgentController, auth *middleware.AuthMiddleware, tenants *middleware.TenantMiddleware) {
	account := params.Public.Group("", auth.RequireAuth())
	resources := tenantResources(account.Group("/tenants"), tenants)
	resources.GET("/agents", agents.ListAgents)
	resources.POST("/agents", agents.CreateAgent)
	resources.PUT("/agents/:id", agents.UpdateAgent)
	resources.PUT("/connections/:id/agent", agents.SetConnectionAgent)
	resources.GET("/teams", agents.ListTeams)
	resources.POST("/teams", agents.CreateTeam)
	resources.PUT("/teams/:id", agents.UpdateTeam)
	resources.GET("/bots", agents.ListBots)
	resources.PUT("/bots/:id", agents.UpdateBot)
}

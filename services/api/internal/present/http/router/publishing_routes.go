package router

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
)

// RegisterPublishingRoutes mounts publishing endpoints under the authenticated, tenant-member-checked group; the
// service decides who may change groups.
func RegisterPublishingRoutes(params Params, groups *controller.PublishingGroupController, auth *middleware.AuthMiddleware, tenants *middleware.TenantMiddleware) {
	account := params.Public.Group("", auth.RequireAuth())
	resources := tenantResources(account.Group("/tenants"), tenants)
	resources.GET("/publishing/access", groups.PublishingAccess)
	resources.GET("/publishing/groups", groups.ListPublishingGroups)
	resources.POST("/publishing/groups", groups.CreatePublishingGroup)
	resources.PUT("/publishing/groups/:id", groups.UpdatePublishingGroup)
	resources.DELETE("/publishing/groups/:id", groups.DeletePublishingGroup)
}

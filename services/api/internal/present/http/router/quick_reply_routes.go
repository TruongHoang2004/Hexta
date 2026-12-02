package router

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
)

// RegisterQuickReplyRoutes mounts the tenant quick reply endpoints under the authenticated, tenant-member-checked
// group. Every active member reads; the service allows only the tenant owner to change them.
func RegisterQuickReplyRoutes(params Params, quickReplies *controller.QuickReplyController, auth *middleware.AuthMiddleware, tenants *middleware.TenantMiddleware) {
	account := params.Public.Group("", auth.RequireAuth())
	resources := tenantResources(account.Group("/tenants"), tenants)
	resources.GET("/quick-replies", quickReplies.ListQuickReplies)
	resources.POST("/quick-replies", quickReplies.CreateQuickReply)
	resources.PUT("/quick-replies/:id", quickReplies.UpdateQuickReply)
	resources.DELETE("/quick-replies/:id", quickReplies.DeleteQuickReply)
}

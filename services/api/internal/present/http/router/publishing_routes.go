package router

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
)

// RegisterPublishingRoutes mounts publishing endpoints under the authenticated, tenant-member-checked group; the
// service decides who may change groups.
func RegisterPublishingRoutes(params Params, groups *controller.PublishingGroupController, posts *controller.PublishingPostController, auth *middleware.AuthMiddleware, tenants *middleware.TenantMiddleware) {
	account := params.Public.Group("", auth.RequireAuth())
	resources := tenantResources(account.Group("/tenants"), tenants)
	resources.GET("/publishing/posts", posts.ListPosts)
	resources.POST("/publishing/posts", posts.CreatePost)
	resources.POST("/publishing/posts/review", posts.ReviewPosts)
	resources.POST("/publishing/posts/bulk", posts.CreateBulk)
	resources.POST("/publishing/posts/bulk/preview", posts.PreviewBulk)
	resources.GET("/publishing/posts/:id", posts.GetPost)
	resources.PUT("/publishing/posts/:id", posts.EditPost)
	resources.POST("/publishing/posts/:id/submit", posts.SubmitPost)
	resources.POST("/publishing/posts/:id/cancel", posts.CancelPost)
	resources.POST("/publishing/posts/:id/publish", posts.PublishPost)
	resources.POST("/publishing/posts/:id/resolve", posts.ResolvePost)
	resources.GET("/publishing/media", posts.ListPhotos)
	resources.POST("/publishing/media", posts.CreatePhoto)
	resources.POST("/publishing/media/:id/complete", posts.CompletePhoto)
	resources.GET("/publishing/library", posts.ListLibrary)
	resources.POST("/publishing/library", posts.CreateLibraryItem)
	resources.PUT("/publishing/library/:id", posts.UpdateLibraryItem)
	resources.DELETE("/publishing/library/:id", posts.DeleteLibraryItem)
	resources.POST("/publishing/library/:id/restore", posts.RestoreLibraryItem)
	resources.POST("/publishing/captions", posts.SuggestCaption)
	resources.GET("/publishing/access", groups.PublishingAccess)
	resources.GET("/publishing/groups", groups.ListPublishingGroups)
	resources.POST("/publishing/groups", groups.CreatePublishingGroup)
	resources.PUT("/publishing/groups/:id", groups.UpdatePublishingGroup)
	resources.DELETE("/publishing/groups/:id", groups.DeletePublishingGroup)
}

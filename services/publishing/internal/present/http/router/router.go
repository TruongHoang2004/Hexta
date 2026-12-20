// Package router mounts the publishing service's HTTP routes.
package router

import (
	"github.com/gin-gonic/gin"
	"go.uber.org/fx"
)

// Authenticator authenticates a request; the publishing service validates the user's JWT statelessly.
type Authenticator interface {
	Authenticate() gin.HandlerFunc
	RequireAuth() gin.HandlerFunc
}

// TenantRequirer rejects callers who are not current members of an active :tenantID workspace.
type TenantRequirer interface {
	RequireTenantMember() gin.HandlerFunc
}

type Params struct {
	fx.In

	Public  *gin.RouterGroup `name:"public"`
	Private *gin.RouterGroup `name:"private"`
}

func CreatePublicRouterGroup(r *gin.Engine) *gin.RouterGroup { return r.Group("/api/v1") }

func CreatePrivateRouterGroup(r *gin.Engine, authMiddleware Authenticator) *gin.RouterGroup {
	private := r.Group("/api/v1")
	private.Use(authMiddleware.Authenticate())
	return private
}

// tenantResources is the authenticated, tenant-member-checked group of a workspace's resources.
func tenantResources(tenantGroup *gin.RouterGroup, tenantMiddleware TenantRequirer) *gin.RouterGroup {
	resources := tenantGroup.Group("/:tenantID")
	resources.Use(func(c *gin.Context) {
		if header := c.GetHeader("X-Tenant-ID"); header != "" && header != c.Param("tenantID") {
			c.AbortWithStatusJSON(400, gin.H{"detail": "tenant route and header conflict"})
			return
		}
	})
	resources.Use(tenantMiddleware.RequireTenantMember())
	return resources
}

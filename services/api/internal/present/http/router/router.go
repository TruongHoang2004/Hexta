package router

import (
	_ "github.com/TruongHoang2004/Hexta/services/api/docs"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"go.uber.org/fx"
)

func RegisterRoutes(
	params Params,
	healthController *controller.HealthController,
	authController *controller.AuthController,
	tenantController *controller.TenantController,
	salesController *controller.SalesController,
	workflows *controller.WorkflowController,
	overview *controller.OverviewController,
	stats *controller.StatsController,
	messagingQuery *controller.MessagingQueryController,
	conversationStream *controller.ConversationStreamController,
	messagingCommands *MessagingCommandGateway,
	channels *controller.ChannelController,
	scripts *controller.ScriptController,
	replySettings *controller.ReplySettingsController,
	knowledge *controller.KnowledgeController,
	onboarding *controller.TenantOnboardingController,
	consultant *controller.AIController,
	authMiddleware *middleware.AuthMiddleware,
	tenantMiddleware *middleware.TenantMiddleware,
) {
	// Root level public routes
	params.Public.GET("/ping", func(c *gin.Context) {
		c.JSON(200, gin.H{"message": "pong"})
	})

	params.Public.GET("/health", healthController.HealthCheck)

	// Auth public routes
	authPublic := params.Public.Group("/auth")
	{
		authPublic.POST("/register", authController.Register)
		authPublic.POST("/login", authController.Login)
		authPublic.POST("/refresh", authController.RefreshToken)
		authPublic.GET("/google/login", authController.GoogleLogin)
		authPublic.GET("/google/callback", authController.GoogleCallback)
	}

	// Auth private routes
	authPrivate := params.Private.Group("/auth")
	{
		authPrivate.POST("/logout", authController.Logout)
	}

	account := params.Public.Group("", authMiddleware.RequireAuth())
	account.POST("/ai/converse", consultant.Converse)
	account.GET("/tenant-requests", onboarding.MyApplications)
	account.POST("/tenant-requests", onboarding.ApplyForTenant)
	account.GET("/platform/access", onboarding.PlatformAccess)
	account.GET("/platform/tenant-requests", onboarding.PlatformApplications)
	account.POST("/platform/tenant-requests/:id/review", onboarding.ReviewApplication)
	account.POST("/invitations/preview", onboarding.PreviewInvitation)
	account.POST("/invitations/accept", onboarding.AcceptInvitation)
	account.POST("/invitations/decline", onboarding.DeclineInvitation)
	// Tenant is derived from the single-use OAuth state; the service rechecks owner authority.
	account.GET("/channels/facebook/oauth/callback", channels.FacebookOAuthCallback)
	account.GET("/channel-types", channels.ListChannelTypes)
	tenantGroup := account.Group("/tenants")
	tenantGroup.GET("", tenantController.GetUserTenants)
	tenantGroup.GET("/:tenantID", tenantController.GetTenant)
	tenantGroup.PUT("/:tenantID", tenantController.UpdateTenant)
	tenantGroup.GET("/:tenantID/users", tenantController.ListMembers)
	tenantGroup.POST("/:tenantID/invitations", onboarding.CreateEmailInvitation)
	tenantGroup.GET("/:tenantID/invitations", onboarding.ListInvitations)
	tenantGroup.POST("/:tenantID/invitations/:id/revoke", onboarding.RevokeInvitation)
	resources := tenantResources(tenantGroup, tenantMiddleware)
	resources.POST("/orders", salesController.CreateOrder)
	resources.GET("/orders", salesController.ListOrders)
	resources.GET("/orders/:id", salesController.GetOrder)
	resources.PUT("/orders/:id", salesController.UpdateOrder)
	resources.POST("/orders/:id/confirm", salesController.ConfirmOrder)
	resources.GET("/customers", salesController.ListCustomers)
	resources.POST("/customers", salesController.CreateCustomer)
	resources.PUT("/customers/:id", salesController.UpdateCustomer)
	resources.DELETE("/customers/:id", salesController.ArchiveCustomer)
	resources.GET("/products", salesController.ListProducts)
	resources.POST("/products", salesController.CreateProduct)
	resources.PUT("/products/:id", salesController.UpdateProduct)
	resources.DELETE("/products/:id", salesController.ArchiveProduct)

	resources.GET("/workflow-definitions", workflows.ListDefinitions)
	resources.POST("/workflow-definitions", workflows.CreateDefinition)
	resources.POST("/workflow-definitions/:id/versions", workflows.PublishVersion)
	resources.GET("/work-items", workflows.ListWork)
	resources.POST("/work-items", workflows.CreateWork)
	resources.GET("/work-items/:id", workflows.GetWork)
	resources.POST("/work-items/:id/handoff", workflows.Handoff)
	resources.POST("/work-items/:id/accept", workflows.Accept)
	resources.POST("/work-items/:id/assign", workflows.Assign)
	resources.POST("/work-items/:id/complete", workflows.Complete)

	// Read-only owner overview; the service enforces owner identity (PRD MVP 6 rule 3).
	resources.GET("/overview", overview.Overview)
	// Tenant statistics from the hourly rollup; every member reads it (the tenant route already requires membership).
	resources.GET("/statistics", stats.Stats)

	resources.GET("/conversations", messagingQuery.List)
	resources.GET("/conversations/summary", messagingQuery.Summary)
	resources.GET("/conversations/stream", conversationStream.Stream)
	resources.GET("/conversations/:id/messages", messagingQuery.Detail)
	resources.GET("/conversations/:id/sessions", messagingQuery.Sessions)
	resources.GET("/turns/:id/attachments/:mediaID", messagingQuery.Attachment)
	registerMessagingCommandRoutes(resources, messagingCommands.Handle)

	resources.POST("/channels/facebook/oauth/start", channels.StartFacebookOAuth)
	// Connections of every type are listed and managed through one resource; only creation differs per type.
	resources.GET("/connections", channels.ListConnections)
	resources.PATCH("/connections/:id", channels.UpdateConnection)
	resources.POST("/channels/facebook/connections", channels.ConnectFacebookPages)
	resources.POST("/channels/telegram/connections", channels.ConnectTelegramBot)
	resources.POST("/channels/testplatform/connections", channels.ConnectTestPlatform)

	// Bot reply scripts (MVP 5); the script service checks membership and the specific script permission.
	resources.GET("/scripts", scripts.ListScripts)
	resources.POST("/scripts", scripts.CreateScript)
	resources.GET("/scripts/:id", scripts.GetScript)
	resources.PUT("/scripts/:id/draft", scripts.SaveScriptDraft)
	resources.POST("/scripts/:id/activate", scripts.ActivateScript)
	resources.POST("/scripts/:id/deactivate", scripts.DeactivateScript)
	resources.POST("/scripts/:id/archive", scripts.ArchiveScript)
	resources.GET("/script-permissions", scripts.ListScriptPermissions)
	resources.GET("/script-permissions/me", scripts.MyScriptPermissions)
	resources.POST("/script-permissions/:userID/grant", scripts.GrantScriptPermission)
	resources.POST("/script-permissions/:userID/revoke", scripts.RevokeScriptPermission)

	// Bot reply mode (MVP 5 FR-5.1); every member reads it, only the owner changes it.
	resources.GET("/settings/reply-mode", replySettings.GetReplyMode)
	resources.PUT("/settings/reply-mode", replySettings.UpdateReplyMode)

	// Knowledge documents the bot may answer from; every member reads, only the owner changes them.
	resources.GET("/knowledge-documents", knowledge.ListKnowledgeDocuments)
	resources.GET("/knowledge-tags", knowledge.ListKnowledgeTags)
	resources.POST("/knowledge-documents", knowledge.CreateKnowledgeDocument)
	resources.PUT("/knowledge-documents/:id", knowledge.UpdateKnowledgeDocument)
	resources.DELETE("/knowledge-documents/:id", knowledge.DeleteKnowledgeDocument)
	// Staff review examples the bot learns from; every member reads, only the owner changes them.
	resources.GET("/review-examples", knowledge.ListReviewExamples)
	resources.PATCH("/review-examples/:id", knowledge.UpdateReviewExample)
	resources.DELETE("/review-examples/:id", knowledge.DeleteReviewExample)

	// Swagger UI
	params.Public.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
}

func CreatePublicRouterGroup(r *gin.Engine) *gin.RouterGroup {
	return r.Group("/api/v1")
}

// Authenticator is the authentication middleware of a process: the monolith checks the session in the core database, the
// standalone publishing service validates the JWT statelessly.
type Authenticator interface {
	Authenticate() gin.HandlerFunc
	RequireAuth() gin.HandlerFunc
}

// TenantRequirer rejects callers who are not current members of an active :tenantID workspace.
type TenantRequirer interface {
	RequireTenantMember() gin.HandlerFunc
}

func CreatePrivateRouterGroup(r *gin.Engine, authMiddleware Authenticator) *gin.RouterGroup {
	private := r.Group("/api/v1")
	private.Use(authMiddleware.Authenticate())
	return private
}

type Params struct {
	fx.In

	Public  *gin.RouterGroup `name:"public"`
	Private *gin.RouterGroup `name:"private"`
}

// tenantResources is the authenticated, tenant-member-checked group shared by every process serving tenant routes.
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

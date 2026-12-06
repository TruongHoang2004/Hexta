package router

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
)

// RegisterBotPlaybookRoutes mounts the bot playbook endpoints under the authenticated, tenant-member-checked group.
// Every active member reads; the service allows only the tenant owner to change a playbook.
func RegisterBotPlaybookRoutes(params Params, playbooks *controller.BotPlaybookController, playground *controller.BotPlaygroundController, auth *middleware.AuthMiddleware, tenants *middleware.TenantMiddleware) {
	account := params.Public.Group("", auth.RequireAuth())
	resources := tenantResources(account.Group("/tenants"), tenants)
	resources.GET("/bot-playbook-presets", playbooks.ListBotPlaybookPresets)
	resources.GET("/bot-permissions/me", playbooks.GetBotConfigureAccess)
	resources.GET("/bot-permissions", playbooks.ListBotConfigureGrants)
	resources.PUT("/bot-permissions/:userID", playbooks.SetBotConfigureGrant)
	resources.GET("/bots/:id/playbook", playbooks.GetBotPlaybook)
	resources.PUT("/bots/:id/playbook/draft", playbooks.SaveBotPlaybookDraft)
	resources.POST("/bots/:id/playbook/publish", playbooks.PublishBotPlaybook)
	resources.POST("/bots/:id/playbook/versions/:versionID/restore", playbooks.RestoreBotPlaybookVersion)
	resources.POST("/bots/:id/playground", playground.RunBotPlayground)
	resources.GET("/bots/:id/tests", playground.ListBotTests)
	resources.POST("/bots/:id/tests", playground.CreateBotTest)
	resources.POST("/bots/:id/tests/run", playground.RunBotTests)
	resources.PUT("/bots/:id/tests/:testID", playground.UpdateBotTest)
	resources.DELETE("/bots/:id/tests/:testID", playground.DeleteBotTest)
}

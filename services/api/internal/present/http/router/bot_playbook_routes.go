package router

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
)

// RegisterBotPlaybookRoutes mounts the bot playbook endpoints under the authenticated, tenant-member-checked group.
// Every active member reads; the service allows only the tenant owner to change a playbook.
func RegisterBotPlaybookRoutes(params Params, playbooks *controller.BotPlaybookController, auth *middleware.AuthMiddleware, tenants *middleware.TenantMiddleware) {
	account := params.Public.Group("", auth.RequireAuth())
	resources := tenantResources(account.Group("/tenants"), tenants)
	resources.GET("/bot-playbook-presets", playbooks.ListBotPlaybookPresets)
	resources.GET("/bots/:id/playbook", playbooks.GetBotPlaybook)
	resources.PUT("/bots/:id/playbook/draft", playbooks.SaveBotPlaybookDraft)
	resources.POST("/bots/:id/playbook/publish", playbooks.PublishBotPlaybook)
	resources.POST("/bots/:id/playbook/versions/:versionID/restore", playbooks.RestoreBotPlaybookVersion)
}

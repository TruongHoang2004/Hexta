package router

import "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"

// RegisterWorkspaceDirectoryRoutes mounts the internal read API of core-platform used by the publishing and bot services. It
// registers nothing unless an internal token is configured, so a default deployment exposes no internal surface.
func RegisterWorkspaceDirectoryRoutes(params Params, workspace *controller.WorkspaceDirectoryController, tools *controller.CatalogToolsController) {
	if !workspace.Enabled() {
		return
	}
	internal := params.Public.Group("/internal/v1/tenants/:tenantID", workspace.RequireToken())
	internal.GET("/scope", workspace.Scope)
	internal.GET("/members", workspace.Members)
	internal.GET("/status", workspace.Status)
	// Read-only catalog facts for the bot runtime, behind the same token.
	internal.GET("/tools/products", tools.Products)
	internal.GET("/tools/stock", tools.Stock)
	internal.GET("/tools/variant", tools.Variant)
	internal.GET("/tools/orders", tools.Orders)
}

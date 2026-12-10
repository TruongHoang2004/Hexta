package router

import "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"

// RegisterWorkspaceDirectoryRoutes mounts the internal read API of core-platform used by the publishing service. It
// registers nothing unless an internal token is configured, so a default deployment exposes no internal surface.
func RegisterWorkspaceDirectoryRoutes(params Params, workspace *controller.WorkspaceDirectoryController) {
	if !workspace.Enabled() {
		return
	}
	internal := params.Public.Group("/internal/v1/tenants/:tenantID", workspace.RequireToken())
	internal.GET("/scope", workspace.Scope)
	internal.GET("/members", workspace.Members)
	internal.GET("/status", workspace.Status)
}

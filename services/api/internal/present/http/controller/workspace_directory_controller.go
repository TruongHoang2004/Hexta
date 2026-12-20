package controller

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/gin-gonic/gin"
)

// WorkspaceDirectoryController is the read-only core API the publishing service calls (design 2026-12-10, section 1):
// workspace standing and membership. It answers only a caller holding the shared internal token and never returns
// personal data beyond the user IDs the caller already supplied.
type WorkspaceDirectoryController struct {
	directory *repository.CoreWorkspaceDirectory
	token     string
}

// NewWorkspaceDirectoryController returns nil-safe state: with an empty token no route is registered.
func NewWorkspaceDirectoryController(directory *repository.CoreWorkspaceDirectory, token string) *WorkspaceDirectoryController {
	return &WorkspaceDirectoryController{directory: directory, token: token}
}

// Enabled reports whether a usable token is configured.
func (ctrl *WorkspaceDirectoryController) Enabled() bool {
	return ctrl.token != "" && !strings.Contains(ctrl.token, "${") && len(ctrl.token) >= 24
}

// RequireToken rejects any request without the bearer internal token, in constant time.
func (ctrl *WorkspaceDirectoryController) RequireToken() gin.HandlerFunc {
	return func(c *gin.Context) {
		got := strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(ctrl.token)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": "UNAUTHORIZED"})
			return
		}
		c.Next()
	}
}

// Scope answers GET /api/v1/internal/v1/tenants/:tenantID/scope?actor=<user>.
func (ctrl *WorkspaceDirectoryController) Scope(c *gin.Context) {
	actor := c.Query("actor")
	if actor == "" || len(actor) > 255 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST"})
		return
	}
	active, member, admin, err := ctrl.directory.Scope(c.Request.Context(), c.Param("tenantID"), actor)
	if err != nil {
		ctrl.fail(c, err.GetHttpStatus())
		return
	}
	c.JSON(http.StatusOK, gin.H{"active": active, "member": member, "admin": admin})
}

// Members answers GET /api/v1/internal/v1/tenants/:tenantID/members?users=a,b: the subset that currently belongs.
func (ctrl *WorkspaceDirectoryController) Members(c *gin.Context) {
	users := splitUsers(c.Query("users"))
	if len(users) == 0 || len(users) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST"})
		return
	}
	members, err := ctrl.directory.CurrentMembers(c.Request.Context(), c.Param("tenantID"), users)
	if err != nil {
		ctrl.fail(c, err.GetHttpStatus())
		return
	}
	if members == nil {
		members = []string{}
	}
	c.JSON(http.StatusOK, gin.H{"members": members})
}

// Status answers GET /api/v1/internal/v1/tenants/:tenantID/status.
func (ctrl *WorkspaceDirectoryController) Status(c *gin.Context) {
	active, err := ctrl.directory.TenantActive(c.Request.Context(), c.Param("tenantID"))
	if err != nil {
		ctrl.fail(c, err.GetHttpStatus())
		return
	}
	c.JSON(http.StatusOK, gin.H{"active": active})
}

func (ctrl *WorkspaceDirectoryController) fail(c *gin.Context, status int) {
	c.JSON(status, gin.H{"code": "ERROR"})
}

func splitUsers(raw string) []string {
	var users []string
	for _, user := range strings.Split(raw, ",") {
		if user = strings.TrimSpace(user); user != "" && len(user) <= 255 {
			users = append(users, user)
		}
	}
	return users
}

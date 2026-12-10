package workspace_test

import (
	"context"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/workspace"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

const token = "workspace-directory-token-0123456789"

// serve mounts the real controller on a test server and counts the calls that reach it.
func serve(t *testing.T, ctrl *controller.WorkspaceDirectoryController) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	calls := &atomic.Int64{}
	engine := gin.New()
	engine.Use(func(c *gin.Context) { calls.Add(1) })
	group := engine.Group("/api/v1/internal/v1/tenants/:tenantID", ctrl.RequireToken())
	group.GET("/scope", ctrl.Scope)
	group.GET("/members", ctrl.Members)
	group.GET("/status", ctrl.Status)
	server := httptest.NewServer(engine)
	t.Cleanup(server.Close)
	return server, calls
}

// The publishing service asks core for workspace standing and membership over the internal API; core answers only
// with the shared token, the client caches, and an outage fails closed except for the workspace status.
func TestWorkspaceDirectoryRoundTripCacheAndOutage(t *testing.T) {
	db := testutil.Database(t)
	tenant, suspended := uuid.NewString(), uuid.NewString()
	for _, row := range []any{
		&model.Tenant{ID: tenant, Name: "T", Slug: tenant, OwnerID: "owner", Status: model.TenantStatusActive},
		&model.Tenant{ID: suspended, Name: "S", Slug: suspended, OwnerID: "owner", Status: model.TenantStatusSuspended},
		&model.TenantMember{TenantID: tenant, UserID: "owner", Role: model.RoleOwner},
		&model.TenantMember{TenantID: tenant, UserID: "sale", Role: model.RoleMember},
	} {
		require.NoError(t, db.Create(row).Error)
	}
	ctrl := controller.NewWorkspaceDirectoryController(repository.NewCoreWorkspaceDirectory(db), token)
	require.True(t, ctrl.Enabled())
	server, calls := serve(t, ctrl)
	client, err := workspace.NewClient(server.URL, token)
	require.NoError(t, err)
	ctx := context.Background()

	active, member, admin, failure := client.Scope(ctx, tenant, "owner")
	require.Nil(t, failure)
	require.True(t, active && member && admin)
	active, member, admin, _ = client.Scope(ctx, tenant, "sale")
	require.True(t, active && member)
	require.False(t, admin, "an employee does not administer the workspace")
	_, member, _, _ = client.Scope(ctx, tenant, "stranger")
	require.False(t, member)

	current, failure := client.CurrentMembers(ctx, tenant, []string{"sale", "stranger", "owner"})
	require.Nil(t, failure)
	require.ElementsMatch(t, []string{"owner", "sale"}, current)

	on, failure := client.TenantActive(ctx, tenant)
	require.Nil(t, failure)
	require.True(t, on)
	off, _ := client.TenantActive(ctx, suspended)
	require.False(t, off)
	unknown, _ := client.TenantActive(ctx, uuid.NewString())
	require.False(t, unknown, "an unknown workspace is not active")

	// A repeated question is answered from the cache.
	before := calls.Load()
	client.Scope(ctx, tenant, "owner")
	client.TenantActive(ctx, tenant)
	require.Equal(t, before, calls.Load())

	// The token is required: a wrong one is refused, and a client cannot even be built with a short one.
	_, err = workspace.NewClient(server.URL, "short")
	require.Error(t, err)
	bad, err := workspace.NewClient(server.URL, "another-token-that-is-long-enough-0")
	require.NoError(t, err)
	_, _, _, failure = bad.Scope(ctx, tenant, "owner")
	require.NotNil(t, failure, "a request without the token fails closed")

	// Core down: standing and membership fail closed for a question not cached; the workspace status that was seen
	// recently keeps answering so dispatch continues.
	server.Close()
	_, _, _, failure = client.Scope(ctx, tenant, "sale-new")
	require.NotNil(t, failure)
	_, failure = client.CurrentMembers(ctx, tenant, []string{"someone"})
	require.NotNil(t, failure)
	fresh, failure := client.TenantActive(ctx, tenant)
	require.Nil(t, failure)
	require.True(t, fresh)
	_, failure = client.TenantActive(ctx, uuid.NewString())
	require.NotNil(t, failure, "a status never seen cannot be invented")
}

func TestWorkspaceDirectoryStaysUnregisteredWithoutAUsableToken(t *testing.T) {
	for _, value := range []string{"", "${WORKSPACE_DIRECTORY_TOKEN}", "short"} {
		require.False(t, controller.NewWorkspaceDirectoryController(nil, value).Enabled(), value)
	}
}

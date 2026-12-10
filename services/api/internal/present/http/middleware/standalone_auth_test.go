package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

const standaloneSecret = "standalone-access-secret-0123456789"

func signToken(t *testing.T, secret, tokenType string, ttl time.Duration, method jwt.SigningMethod) string {
	t.Helper()
	claims := service.JWTClaims{SessionID: 7, UserID: "user-1", TokenType: tokenType,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(ttl)), IssuedAt: jwt.NewNumericDate(time.Now())}}
	signed, err := jwt.NewWithClaims(method, claims).SignedString([]byte(secret))
	require.NoError(t, err)
	return signed
}

func call(t *testing.T, handler gin.HandlerFunc, header string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/t/:tenantID", handler, func(c *gin.Context) { c.JSON(200, gin.H{"user": c.GetString("userID")}) })
	request := httptest.NewRequest(http.MethodGet, "/t/tenant-1", nil)
	if header != "" {
		request.Header.Set("Authorization", header)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	return recorder
}

func TestStatelessAuthAcceptsOnlyAValidAccessToken(t *testing.T) {
	m := NewStatelessAuthMiddleware(standaloneSecret)
	good := signToken(t, standaloneSecret, service.TokenTypeAccess, time.Hour, jwt.SigningMethodHS256)
	response := call(t, m.RequireAuth(), "Bearer "+good)
	require.Equal(t, 200, response.Code)
	require.Contains(t, response.Body.String(), "user-1")

	for name, header := range map[string]string{
		"no token":      "",
		"wrong key":     "Bearer " + signToken(t, "another-secret-0123456789-abcdef", service.TokenTypeAccess, time.Hour, jwt.SigningMethodHS256),
		"expired":       "Bearer " + signToken(t, standaloneSecret, service.TokenTypeAccess, -time.Minute, jwt.SigningMethodHS256),
		"refresh token": "Bearer " + signToken(t, standaloneSecret, "refresh", time.Hour, jwt.SigningMethodHS256),
		"garbage":       "Bearer not-a-jwt",
		"other scheme":  "Basic " + good,
	} {
		require.Equal(t, 401, call(t, m.RequireAuth(), header).Code, name)
	}
}

type fakeScope struct {
	active, member bool
	err            *apperrors.Error
}

func (f fakeScope) Scope(context.Context, string, string) (bool, bool, bool, *apperrors.Error) {
	return f.active, f.member, false, f.err
}

func TestDirectoryTenantMiddlewareRequiresAnActiveMembership(t *testing.T) {
	authed := func(scope fakeScope) *httptest.ResponseRecorder {
		gin.SetMode(gin.TestMode)
		engine := gin.New()
		engine.GET("/t/:tenantID", func(c *gin.Context) { c.Set("userID", "user-1") }, NewDirectoryTenantMiddleware(scope).RequireTenantMember(), func(c *gin.Context) { c.Status(200) })
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/t/tenant-1", nil))
		return recorder
	}
	require.Equal(t, 200, authed(fakeScope{active: true, member: true}).Code)
	require.Equal(t, 403, authed(fakeScope{active: true, member: false}).Code, "not a member")
	require.Equal(t, 403, authed(fakeScope{active: false, member: true}).Code, "suspended workspace")
	require.Equal(t, 500, authed(fakeScope{err: apperrors.ErrSystemError(context.Background(), "down")}).Code, "core unavailable fails closed")

	// Without an authenticated user nothing is asked of core.
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/t/:tenantID", NewDirectoryTenantMiddleware(fakeScope{active: true, member: true}).RequireTenantMember(), func(c *gin.Context) { c.Status(200) })
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/t/tenant-1", nil))
	require.Equal(t, 401, recorder.Code)
}

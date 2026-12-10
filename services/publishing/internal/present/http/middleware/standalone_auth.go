package middleware

import (
	"context"
	"fmt"
	"strings"

	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/common"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

// StatelessAuthMiddleware authenticates the standalone publishing service (design 2026-12-10, section 1): it verifies
// the access JWT's signature, expiry and token type with the shared signing key and reads the user from its claims. It
// never reads core's session table, so a session revoked in core stays valid here until the access token expires (the
// access token lifetime bounds the lag); membership is still checked against core on every tenant request.
const tokenTypeAccess = "access"

// jwtClaims are the claims core-platform puts in its access tokens.
type jwtClaims struct {
	SessionID int64  `json:"session_id"`
	UserID    string `json:"user_id"`
	Email     string `json:"email,omitempty"`
	TokenType string `json:"token_type,omitempty"`
	jwt.RegisteredClaims
}

type StatelessAuthMiddleware struct{ secret []byte }

func NewStatelessAuthMiddleware(accessTokenSecret string) *StatelessAuthMiddleware {
	return &StatelessAuthMiddleware{secret: []byte(accessTokenSecret)}
}

func (m *StatelessAuthMiddleware) parse(tokenStr string) (*jwtClaims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &jwtClaims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return m.secret, nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*jwtClaims)
	if !ok || !token.Valid || claims.UserID == "" {
		return nil, fmt.Errorf("invalid token claims")
	}
	if claims.TokenType != "" && claims.TokenType != tokenTypeAccess {
		return nil, fmt.Errorf("invalid token type")
	}
	return claims, nil
}

func (m *StatelessAuthMiddleware) Authenticate() gin.HandlerFunc {
	return func(c *gin.Context) {
		tokenStr := ""
		if parts := strings.SplitN(c.GetHeader("Authorization"), " ", 2); len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			tokenStr = strings.TrimSpace(parts[1])
		}
		if tokenStr == "" {
			if cookie, err := c.Cookie("auth_token"); err == nil {
				tokenStr = cookie
			}
		}
		if tokenStr == "" {
			deny(c, errors.ErrUnauthorized(c.Request.Context()).SetDetail("Authorization token is required"))
			return
		}
		claims, err := m.parse(tokenStr)
		if err != nil {
			deny(c, errors.ErrUnauthorized(c.Request.Context()).SetDetail("Invalid access token"))
			return
		}
		info := &types.AuthInfo{UserID: claims.UserID, SessionID: claims.SessionID}
		c.Set("auth_info", info)
		c.Set("user_id", info.UserID)
		c.Set("userID", info.UserID)
		c.Set("session_id", info.SessionID)
		c.Set("sessionID", info.SessionID)
		c.Request = c.Request.WithContext(common.SetAuthInfo(c.Request.Context(), info))
		c.Next()
	}
}

func (m *StatelessAuthMiddleware) RequireAuth() gin.HandlerFunc { return m.Authenticate() }

func deny(c *gin.Context, err *errors.Error) {
	c.JSON(err.GetHttpStatus(), errors.ConvertErrorToResponse(err))
	c.Abort()
}

// WorkspaceScope answers workspace standing for the standalone tenant middleware (satisfied by core's workspace
// directory client).
type WorkspaceScope interface {
	Scope(ctx context.Context, tenant, actor string) (active, member, admin bool, err *errors.Error)
}

// DirectoryTenantMiddleware requires the caller to be a current member of an active workspace, asking core through
// the workspace directory instead of reading tenant tables.
type DirectoryTenantMiddleware struct{ workspace WorkspaceScope }

func NewDirectoryTenantMiddleware(workspace WorkspaceScope) *DirectoryTenantMiddleware {
	return &DirectoryTenantMiddleware{workspace: workspace}
}

func (m *DirectoryTenantMiddleware) RequireTenantMember() gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetString("userID")
		if userID == "" {
			deny(c, errors.ErrUnauthorized(c.Request.Context()).SetDetail("Authorization token is required"))
			return
		}
		active, member, _, err := m.workspace.Scope(c.Request.Context(), c.Param("tenantID"), userID)
		if err != nil {
			deny(c, err)
			return
		}
		if !member || !active {
			// The same answer for a workspace that does not exist, is suspended or does not include the caller.
			deny(c, errors.ErrForbidden(c.Request.Context()).SetDetail("active workspace membership required"))
			return
		}
		c.Next()
	}
}

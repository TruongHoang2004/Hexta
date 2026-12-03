package middleware

import (
	"strings"

	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/bottoken"
	"github.com/gin-gonic/gin"
)

// BotAgentKey is the gin context key holding the verified bot agent ID on the bot action routes.
const BotAgentKey = "bot_agent_id"

// BotAuthMiddleware authenticates a bot runtime on the bot action endpoints (agent conversation P8a): a short-lived
// token minted with the messaging bot token secret, scoped to one tenant and one bot agent. It never accepts a user
// session, and a user token never passes it. Without a valid secret the endpoints answer 503.
type BotAuthMiddleware struct {
	signer *bottoken.Signer
}

func NewBotAuthMiddleware(cfg *config.Config) *BotAuthMiddleware {
	secret := cfg.Messaging.BotTokenSecret
	if secret == "" || strings.Contains(secret, "${") || secret == cfg.JWT.AccessTokenSecret || secret == cfg.JWT.RefreshTokenSecret {
		return &BotAuthMiddleware{}
	}
	signer, err := bottoken.New(secret)
	if err != nil {
		return &BotAuthMiddleware{}
	}
	return &BotAuthMiddleware{signer: signer}
}

// NewBotAuthMiddlewareWithSigner is for tests and tools that already hold a signer.
func NewBotAuthMiddlewareWithSigner(signer *bottoken.Signer) *BotAuthMiddleware {
	return &BotAuthMiddleware{signer: signer}
}

// Require verifies the bearer bot token and that it names the :tenantID of the path.
func (m *BotAuthMiddleware) Require() gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		if m.signer == nil {
			err := errors.ErrSystemError(ctx, "bot actions are not configured").SetHTTPStatus(503)
			c.JSON(err.GetHttpStatus(), errors.ConvertErrorToResponse(err))
			c.Abort()
			return
		}
		parts := strings.SplitN(c.GetHeader("Authorization"), " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			err := errors.ErrUnauthorized(ctx).SetDetail("bot token required")
			c.JSON(err.GetHttpStatus(), errors.ConvertErrorToResponse(err))
			c.Abort()
			return
		}
		caller, verr := m.signer.Verify(strings.TrimSpace(parts[1]))
		if verr != nil {
			err := errors.ErrUnauthorized(ctx).SetDetail("invalid bot token")
			c.JSON(err.GetHttpStatus(), errors.ConvertErrorToResponse(err))
			c.Abort()
			return
		}
		if caller.TenantID != c.Param("tenantID") {
			err := errors.ErrForbidden(ctx).SetDetail("the bot token is for another workspace")
			c.JSON(err.GetHttpStatus(), errors.ConvertErrorToResponse(err))
			c.Abort()
			return
		}
		c.Set(BotAgentKey, caller.AgentID)
		c.Next()
	}
}

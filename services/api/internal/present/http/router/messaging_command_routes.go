package router

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
	"github.com/gin-gonic/gin"
)

// registerMessagingCommandRoutes mounts every conversation write endpoint; the handler decides where it runs.
func registerMessagingCommandRoutes(resources *gin.RouterGroup, handle func(string) gin.HandlerFunc) {
	for _, route := range []struct{ path, name string }{
		{"/simulator/messages", "Inbound"},
		{"/turns/:id/claim", "Claim"},
		{"/turns/:id/assign", "Assign"},
		{"/turns/:id/handoff", "Handoff"},
		{"/turns/:id/return-to-bot", "ReturnToBot"},
		{"/turns/:id/resolve", "Resolve"},
		{"/turns/:id/send-simulation", "Send"},
		{"/turns/:id/messages", "SendChannel"},
		{"/turns/:id/attachments", "CreateAttachment"},
		{"/turns/:id/attachments/:mediaID/complete", "CompleteAttachment"},
		{"/turns/:id/proposals/:proposalID/send", "SendProposal"},
		{"/turns/:id/proposals/:proposalID/discard", "DiscardProposal"},
		{"/turns/:id/regenerate-proposal", "RegenerateProposal"},
		{"/turns/:id/close", "CloseSession"},
		{"/turns/:id/outcome", "UpdateSessionOutcome"},
		// Agent actions (agent conversation migration P5); the legacy turn routes above wrap the same transitions.
		{"/turns/:id/actions/send", "ActionSend"},
		{"/turns/:id/actions/transfer", "ActionTransfer"},
		{"/turns/:id/actions/resolve", "ActionResolve"},
		// Drafts (agent conversation migration P6); the legacy proposal routes above wrap the same transitions.
		{"/turns/:id/actions/ask-bot", "ActionAskBot"},
		{"/drafts/:draftID/approve", "ApproveDraft"},
		{"/drafts/:draftID/reject", "RejectDraft"},
	} {
		resources.POST(route.path, handle(route.name))
	}
}

// registerBotActionRoutes mounts the bot agent actions (agent conversation P8a) on the messaging command process only:
// a bot runtime calls them directly with a bot token; the public API gateway does not forward them.
func registerBotActionRoutes(bot *gin.RouterGroup, commands *controller.MessagingCommandController) {
	bot.POST("/turns/:id/actions/send", commands.BotSend)
	bot.POST("/turns/:id/actions/transfer", commands.BotTransfer)
}

// RegisterMessagingCommandRoutes is the whole HTTP surface of the messaging command process.
func RegisterMessagingCommandRoutes(params Params, health *controller.HealthController, auth *middleware.AuthMiddleware, tenants *middleware.TenantMiddleware, bots *middleware.BotAuthMiddleware, commands *controller.MessagingCommandController) {
	params.Public.GET("/health", health.HealthCheck)
	registerBotActionRoutes(params.Public.Group("/bot/tenants/:tenantID", bots.Require()), commands)
	account := params.Public.Group("", auth.RequireAuth())
	resources := tenantResources(account.Group("/tenants"), tenants)
	registerMessagingCommandRoutes(resources, func(name string) gin.HandlerFunc {
		switch name {
		case "Inbound":
			return commands.Inbound
		case "Claim":
			return commands.Claim
		case "Assign":
			return commands.Assign
		case "Handoff":
			return commands.Handoff
		case "ReturnToBot":
			return commands.ReturnToBot
		case "Resolve":
			return commands.Resolve
		case "Send":
			return commands.Send
		case "SendProposal":
			return commands.SendProposal
		case "DiscardProposal":
			return commands.DiscardProposal
		case "RegenerateProposal":
			return commands.RegenerateProposal
		case "CloseSession":
			return commands.CloseSession
		case "UpdateSessionOutcome":
			return commands.UpdateSessionOutcome
		case "CreateAttachment":
			return commands.CreateAttachment
		case "CompleteAttachment":
			return commands.CompleteAttachment
		case "ActionSend":
			return commands.ActionSend
		case "ActionTransfer":
			return commands.ActionTransfer
		case "ActionResolve":
			return commands.ActionResolve
		case "ActionAskBot":
			return commands.ActionAskBot
		case "ApproveDraft":
			return commands.ApproveDraft
		case "RejectDraft":
			return commands.RejectDraft
		default:
			return commands.SendChannel
		}
	})
}

// MessagingCommandGateway forwards conversation writes to the command process, so this API never writes them.
type MessagingCommandGateway struct{ proxy *httputil.ReverseProxy }

func NewMessagingCommandGateway(cfg *config.Config) *MessagingCommandGateway {
	target, err := url.Parse(cfg.Messaging.CommandURL)
	if cfg.Messaging.CommandURL == "" || err != nil || target.Host == "" {
		return &MessagingCommandGateway{}
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.ModifyResponse = dropUpstreamCORS
	return &MessagingCommandGateway{proxy: proxy}
}

// dropUpstreamCORS removes the command process's CORS headers from a forwarded response. This API's own CORS
// middleware has already set them on the response; keeping both sends Access-Control-Allow-Origin twice, which
// browsers reject, so every conversation write from a cross-origin Desk failed (uploads, claims, sends).
func dropUpstreamCORS(response *http.Response) error {
	for name := range response.Header {
		if strings.HasPrefix(name, "Access-Control-") {
			response.Header.Del(name)
		}
	}
	vary := response.Header.Values("Vary")
	response.Header.Del("Vary")
	for _, value := range vary {
		for _, field := range strings.Split(value, ",") {
			field = strings.TrimSpace(field)
			if field != "" && !strings.EqualFold(field, "Origin") && !strings.HasPrefix(strings.ToLower(field), "access-control-") {
				response.Header.Add("Vary", field)
			}
		}
	}
	return nil
}

func (g *MessagingCommandGateway) Handle(string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if g.proxy == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"detail": "messaging command service is not configured"})
			return
		}
		g.proxy.ServeHTTP(c.Writer, c.Request)
	}
}

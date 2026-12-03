package controller

import (
	"context"
	"net/http"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/agent/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// AgentController serves the agent model: agents, teams and inboxes (read for members) and the inbox routing rule
// (changed by the owner; agent conversation P4).
type AgentController struct {
	*baseController
	agents   *service.AgentService
	settings *service.ReplySettingsService
}

func NewAgentController(validate *validator.Validate, agents *service.AgentService, settings *service.ReplySettingsService) *AgentController {
	return &AgentController{NewBaseController(validate), agents, settings}
}

// ListAgents
// @Summary List the tenant's agents
// @Description Active tenant membership required. Human agents mirror tenant members (member_id is the member's user ID); the bot agent's status and review_policy are the routing rule of the default inbox (disabled when the reply mode is off, review required in suggest, no review in auto_send). Bot agents first, then by creation time and id (at most 500).
// @Tags Agents
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} response.Response[dto.AgentsResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/agents [get]
func (ctrl *AgentController) ListAgents(c *gin.Context) {
	agentList(ctrl, c, ctrl.agents.Agents, httpmap.Agents)
}

// ListTeams
// @Summary List the tenant's teams
// @Description Active tenant membership required. Every tenant has a default "Sales" team holding every member's human agent. Default first, then by name and id (at most 100); agent_ids ordered by id. Read-only.
// @Tags Agents
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} response.Response[dto.TeamsResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/teams [get]
func (ctrl *AgentController) ListTeams(c *gin.Context) {
	agentList(ctrl, c, ctrl.agents.Teams, httpmap.Teams)
}

// ListInboxes
// @Summary List the tenant's inboxes
// @Description Active tenant membership required. Every tenant has a default inbox holding its non-disconnected channel connections. New conversations of an inbox go to first_agent_id when it is an active bot agent (reply mode suggest or auto_send), otherwise to the fallback_team_id queue. Default first, then by name and id (at most 100); connection_ids ordered by id.
// @Tags Agents
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} response.Response[dto.InboxesResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/inboxes [get]
func (ctrl *AgentController) ListInboxes(c *gin.Context) {
	agentList(ctrl, c, ctrl.agents.Inboxes, httpmap.Inboxes)
}

// UpdateInbox
// @Summary Change an inbox's routing rule
// @Description Tenant owner only. Replaces the routing rule of the default inbox (409 for any other inbox while one bot serves one inbox per tenant): bot_enabled lets the bot agent take new conversations, otherwise they wait in the fallback_team_id queue (a team of this tenant); review_required makes every bot reply wait for staff review. The bot settings are the reply mode (GET/PUT settings/reply-mode reads and writes the same state): bot off is off, bot on with review is suggest, without review auto_send. A change bumps the reply settings version, clears auto_send_answers outside auto_send, never moves existing conversations and never sends existing proposals; a conversation still under bot handling is handed to staff (reason bot_off) by its next customer message. No optimistic version: the last write wins.
// @Tags Agents
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Inbox ID"
// @Param request body dto.UpdateInboxRequest true "Routing rule"
// @Success 200 {object} response.Response[dto.InboxSettingsResponse]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/inboxes/{id} [put]
func (ctrl *AgentController) UpdateInbox(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	var input dto.UpdateInboxRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4*1024)
	if err := c.ShouldBindJSON(&input); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid JSON request"))
		return
	}
	if err := ctrl.ValidateRequest(c.Request.Context(), input); err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.settings.UpdateInbox(c.Request.Context(), tenant, actor, c.Param("id"),
		types.InboxUpdate{BotEnabled: *input.BotEnabled, ReviewRequired: *input.ReviewRequired, FallbackTeamID: input.FallbackTeamID})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.InboxSettings(result))
}

// agentList validates the tenant path ID, reads one list as the authenticated actor and maps it to its DTO.
func agentList[T, D any](ctrl *AgentController, c *gin.Context, read func(context.Context, string, string) ([]T, *apperrors.Error), toDTO func([]T) D) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := read(c.Request.Context(), tenant, actor)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, toDTO(result))
}

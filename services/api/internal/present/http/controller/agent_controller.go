package controller

import (
	"context"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/agent/httpmap"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// AgentController serves the read-only agent model foundation: agents, teams and inboxes. No conversation
// behavior uses them yet.
type AgentController struct {
	*baseController
	agents *service.AgentService
}

func NewAgentController(validate *validator.Validate, agents *service.AgentService) *AgentController {
	return &AgentController{NewBaseController(validate), agents}
}

// ListAgents
// @Summary List the tenant's agents
// @Description Active tenant membership required. Human agents mirror tenant members (member_id is the member's user ID); the bot agent follows the reply mode (disabled when off, review required in suggest, no review in auto_send). Bot agents first, then by creation time and id (at most 500). Read-only; no conversation behavior uses agents yet.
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
// @Description Active tenant membership required. Every tenant has a default inbox holding its non-disconnected channel connections; first_agent_id is the bot agent while the reply mode is not off, fallback_team_id the default team. Default first, then by name and id (at most 100); connection_ids ordered by id. Read-only.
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

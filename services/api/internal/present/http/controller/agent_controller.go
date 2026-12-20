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

// AgentController serves the agent model: agents, teams and bots (read for members) and the routing settings (changed
// by the owner; EPIC-013 R3): routing agents, teams, connections' agents and AI bot settings.
type AgentController struct {
	*baseController
	agents   *service.AgentService
	settings *service.AgentSettingsService
}

func NewAgentController(validate *validator.Validate, agents *service.AgentService, settings *service.AgentSettingsService) *AgentController {
	return &AgentController{NewBaseController(validate), agents, settings}
}

// ListAgents
// @Summary List the tenant's agents
// @Description Active tenant membership required. Routing agents are bot agents (type bot, kind ai: an AI bot; status and review_policy are its enabled and review settings) and team agents (type team); each lists the connections routed to it (connection_ids; a connection without its own agent counts for the default agent, is_default). Human agents mirror tenant members (member_id) until the agent rows are contracted. Bot agents first, then by creation time and id (at most 500).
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
// @Description Active tenant membership required. Every tenant has a default "Sales" team holding every member. Default first, then by name and id (at most 100); member_ids and agent_ids ordered. A team agent routes conversations to a team; a bot agent hands them over to its team.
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

// bindAgentJSON reads a small JSON body and validates it.
func (ctrl *AgentController) bindAgentJSON(c *gin.Context, input any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4*1024)
	if err := c.ShouldBindJSON(input); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid JSON request"))
		return false
	}
	if err := ctrl.ValidateRequest(c.Request.Context(), input); err != nil {
		ctrl.ErrorData(c, err)
		return false
	}
	return true
}

func agentInput(kind, name, team string, enabled, review bool, minutes int, isDefault bool) types.AgentInput {
	return types.AgentInput{Kind: kind, Name: name, TeamID: team, Enabled: enabled, ReviewRequired: review, InactivityMinutes: minutes, Default: isDefault}
}

// CreateAgent
// @Summary Create a routing agent
// @Description Tenant owner only (EPIC-013 R3). kind ai creates a bot agent together with its AI bot (enabled and review_required set its state; team_id is its fallback team); kind team creates a team agent of team_id. The agent routes nothing until a connection names it (PUT connections/{id}/agent) or it becomes the default agent (is_default). session_inactivity_minutes (60–10080, default 1440) closes an inactive session. 409 when the tenant already has 100 routing agents.
// @Tags Agents
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.CreateAgentRequest true "Agent"
// @Success 200 {object} response.Response[dto.Agent]
// @Failure 400,401,403,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/agents [post]
func (ctrl *AgentController) CreateAgent(c *gin.Context) {
	var input dto.CreateAgentRequest
	if !ctrl.messagingResourceIDs(c) || !ctrl.bindAgentJSON(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.settings.CreateAgent(c.Request.Context(), tenant, actor, agentInput(input.Kind, input.Name, input.TeamID, input.Enabled, input.ReviewRequired,
		input.SessionInactivityMinutes, input.IsDefault))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Agent(result))
}

// UpdateAgent
// @Summary Replace a routing agent's settings
// @Description Tenant owner only (EPIC-013 R3). Sets the name, team (a team agent's team, a bot agent's fallback team) and session_inactivity_minutes; a bot agent also takes enabled (disabled: new conversations wait for its team, and a bot-handled conversation is handed to staff by its next customer message) and review_required (every reply waits for staff review). is_default true makes it the default agent; the current default cannot be set false. 404 for a human agent row or another tenant's agent. No optimistic version: the last write wins.
// @Tags Agents
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Agent ID"
// @Param request body dto.UpdateAgentRequest true "Agent"
// @Success 200 {object} response.Response[dto.Agent]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/agents/{id} [put]
func (ctrl *AgentController) UpdateAgent(c *gin.Context) {
	var input dto.UpdateAgentRequest
	if !ctrl.messagingResourceIDs(c) || !ctrl.bindAgentJSON(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.settings.UpdateAgent(c.Request.Context(), tenant, actor, c.Param("id"), agentInput("", input.Name, input.TeamID, input.Enabled,
		input.ReviewRequired, input.SessionInactivityMinutes, input.IsDefault))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Agent(result))
}

// SetConnectionAgent
// @Summary Set the agent of a channel connection
// @Description Tenant owner only (EPIC-013 R3). New conversations of the connection go to the agent (a bot or team agent of the tenant). Existing conversations keep their control; their next customer message follows the new agent. 400 for an agent that is not a bot or team agent of this tenant; 404 for an unknown connection.
// @Tags Agents
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Channel connection ID"
// @Param request body dto.ConnectionAgentRequest true "Agent"
// @Success 200 {object} response.Response[dto.Agent]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/connections/{id}/agent [put]
func (ctrl *AgentController) SetConnectionAgent(c *gin.Context) {
	var input dto.ConnectionAgentRequest
	if !ctrl.messagingResourceIDs(c) || !ctrl.bindAgentJSON(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.settings.SetConnectionAgent(c.Request.Context(), tenant, actor, c.Param("id"), types.ConnectionAgentInput{AgentID: input.AgentID})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Agent(result))
}

// ListBots
// @Summary List the tenant's bots
// @Description Active tenant membership required. The tenant's AI bots, each with its bot agent's state (enabled, review_required) and AI answer opt-ins. Default bot first, then by creation time (at most 100).
// @Tags Agents
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} response.Response[dto.BotsResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots [get]
func (ctrl *AgentController) ListBots(c *gin.Context) {
	agentList(ctrl, c, ctrl.agents.Bots, httpmap.Bots)
}

// UpdateBot
// @Summary Replace a bot's name and state
// @Description Tenant owner only. enabled lets the bot agent take new conversations of the connections routed to it (disabled: they wait for its team, and a bot-handled conversation is handed to staff by its next customer message); review_required makes every reply wait for staff review; the AI answer opt-ins apply only while the bot is enabled without review. PUT agents/{id} changes the same name, enabled and review fields.
// @Tags Agents
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Bot ID"
// @Param request body dto.UpdateBotRequest true "Bot"
// @Success 200 {object} response.Response[dto.Bot]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots/{id} [put]
func (ctrl *AgentController) UpdateBot(c *gin.Context) {
	var input dto.UpdateBotRequest
	if !ctrl.messagingResourceIDs(c) || !ctrl.bindAgentJSON(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.settings.UpdateBot(c.Request.Context(), tenant, actor, c.Param("id"), types.BotInput{Name: input.Name, Enabled: *input.Enabled, ReviewRequired: *input.ReviewRequired,
		AutoSendAnswers: input.AutoSendAnswers, AutoSendWrittenAnswers: input.AutoSendWrittenAnswers})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Bot(result))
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

// CreateTeam
// @Summary Create a team
// @Description Tenant owner only. A team of 1–500 current members, named by user ID (member_ids) or human agent ID (agent_ids). A team agent routes conversations to it; a bot agent hands them over to it.
// @Tags Agents
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.TeamRequest true "Team"
// @Success 200 {object} response.Response[dto.Team]
// @Failure 400,401,403,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/teams [post]
func (ctrl *AgentController) CreateTeam(c *gin.Context) {
	var input dto.TeamRequest
	if !ctrl.messagingResourceIDs(c) || !ctrl.bindAgentJSON(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.settings.CreateTeam(c.Request.Context(), tenant, actor, types.TeamInput{Name: input.Name, MemberIDs: input.MemberIDs, AgentIDs: input.AgentIDs})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Team(result))
}

// UpdateTeam
// @Summary Replace a team's name and members
// @Description Tenant owner only. The default team follows the tenant's members and cannot be edited.
// @Tags Agents
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Team ID"
// @Param request body dto.TeamRequest true "Team"
// @Success 200 {object} response.Response[dto.Team]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/teams/{id} [put]
func (ctrl *AgentController) UpdateTeam(c *gin.Context) {
	var input dto.TeamRequest
	if !ctrl.messagingResourceIDs(c) || !ctrl.bindAgentJSON(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.settings.UpdateTeam(c.Request.Context(), tenant, actor, c.Param("id"), types.TeamInput{Name: input.Name, MemberIDs: input.MemberIDs, AgentIDs: input.AgentIDs})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Team(result))
}

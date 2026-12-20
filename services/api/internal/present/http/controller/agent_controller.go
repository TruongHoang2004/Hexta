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
// @Description Active tenant membership required. Every tenant has a default "Sales" team holding every member's human agent. Default first, then by name and id (at most 100); agent_ids ordered by id. The owner creates other teams for team bots.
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

func inboxInput(input dto.InboxRequest) types.InboxInput {
	return types.InboxInput{Name: input.Name, BotID: input.BotID, FirstAgentID: input.FirstAgentID, FallbackTeamID: input.FallbackTeamID, InactivityMinutes: input.TurnInactivityMinutes}
}

// CreateInbox
// @Summary Create an inbox
// @Description Tenant owner only (agent conversation P7b). A new inbox has no channel connections; move connections into it with PUT inboxes/{id}/connections/{connectionID}. bot_id names the bot that replies on its channels (empty: none, conversations go straight to fallback_team_id's queue). turn_inactivity_minutes (60–10080, default 1440) closes an inactive open conversation.
// @Tags Agents
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.InboxRequest true "Inbox"
// @Success 200 {object} response.Response[dto.InboxSettingsResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/inboxes [post]
func (ctrl *AgentController) CreateInbox(c *gin.Context) {
	var input dto.InboxRequest
	if !ctrl.messagingResourceIDs(c) || !ctrl.bindAgentJSON(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.settings.CreateInbox(c.Request.Context(), tenant, actor, inboxInput(input))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.InboxSettings(result))
}

// UpdateInbox
// @Summary Replace an inbox's settings
// @Description Tenant owner only (agent conversation P7b; replaces the P4 bot_enabled/review_required body, which now lives on the bot). Sets the inbox's name, the bot that replies on its channels (bot_id; empty: none, conversations go straight to fallback_team_id's queue), the fallback team and turn_inactivity_minutes (60–10080, default 1440). A bot's enabled/review state is changed with PUT bots/{id}. Changing the default inbox's bot changes the reply mode (GET settings/reply-mode reads it; the settings version moves on and auto_send_answers is cleared outside auto_send). Existing conversations keep their control; bot-handled ones answer the next customer message with the new bot. No optimistic version: the last write wins.
// @Tags Agents
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Inbox ID"
// @Param request body dto.InboxRequest true "Inbox"
// @Success 200 {object} response.Response[dto.InboxSettingsResponse]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/inboxes/{id} [put]
func (ctrl *AgentController) UpdateInbox(c *gin.Context) {
	var input dto.InboxRequest
	if !ctrl.messagingResourceIDs(c) || !ctrl.bindAgentJSON(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.settings.UpdateInbox(c.Request.Context(), tenant, actor, c.Param("id"), inboxInput(input))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.InboxSettings(result))
}

// MoveConnection
// @Summary Move a channel connection into an inbox
// @Description Tenant owner only (agent conversation P7b). The connection's conversations follow the target inbox's bot, fallback team and inactivity window from their next customer message. 404 when the connection is not in an inbox of this tenant (unknown or disconnected). Moving into its current inbox is a no-op.
// @Tags Agents
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Inbox ID"
// @Param connectionID path string true "Channel connection ID"
// @Success 200 {object} response.Response[dto.InboxSettingsResponse]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/inboxes/{id}/connections/{connectionID} [put]
func (ctrl *AgentController) MoveConnection(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.settings.MoveConnection(c.Request.Context(), tenant, actor, c.Param("id"), c.Param("connectionID"))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.InboxSettings(result))
}

// ListBots
// @Summary List the tenant's bots
// @Description Active tenant membership required (agent conversation P7b). Each bot has one bot agent whose state (enabled, review_required) applies to every inbox in inbox_ids. Default bot first, then by creation time (at most 50).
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

// CreateBot
// @Summary Create a bot
// @Description Tenant owner only (agent conversation P7b). The bot replies nowhere until an inbox names it (PUT inboxes/{id} bot_id). 409 when the tenant already has 50 bots.
// @Tags Agents
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.CreateBotRequest true "Bot"
// @Success 200 {object} response.Response[dto.Bot]
// @Failure 400,401,403,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots [post]
func (ctrl *AgentController) CreateBot(c *gin.Context) {
	var input dto.CreateBotRequest
	if !ctrl.messagingResourceIDs(c) || !ctrl.bindAgentJSON(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.settings.CreateBot(c.Request.Context(), tenant, actor, types.BotInput{Name: input.Name, Brain: input.Brain, TeamID: input.TeamID, Enabled: *input.Enabled, ReviewRequired: *input.ReviewRequired})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Bot(result))
}

// UpdateBot
// @Summary Replace a bot's name and state
// @Description Tenant owner only (agent conversation P7b). enabled lets the bot take new conversations of the inboxes that name it (disabled: they go to the fallback team, and a bot-handled conversation is handed to staff by its next customer message); review_required makes every reply wait for staff review. Changing the default inbox's bot changes the reply mode accordingly.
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
	result, err := ctrl.settings.UpdateBot(c.Request.Context(), tenant, actor, c.Param("id"), types.BotInput{Name: input.Name, TeamID: input.TeamID, Enabled: *input.Enabled, ReviewRequired: *input.ReviewRequired,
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
// @Description Tenant owner only (owner decision 2026-12-06). A team of 1–500 active members; a team bot gives an inbox's new conversations to its member with the fewest open conversations.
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

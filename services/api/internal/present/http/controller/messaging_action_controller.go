package controller

import (
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
)

// Agent action endpoints (agent conversation migration P5). The legacy turn command routes stay as thin wrappers
// over the same service transitions.

// actionError writes an agent action failure; a turn version conflict carries the current turn as its data.
func (ctrl *MessagingCommandController) actionError(c *gin.Context, err *apperrors.Error) {
	if turn, ok := err.Data.(types.MessagingTurn); ok {
		err.Data = httpmap.Turn(turn)
	} else {
		err.Data = nil
	}
	ctrl.ErrorData(c, err)
}

// ActionSend
// @Summary Send a channel reply as the turn's assignee (agent action)
// @Description The caller's active human agent must hold the turn under staff control; the conversation's channel connection must be active. Records the message as sending with a single-attempt delivery intent, like the legacy channel send. Retrying the same client_message_id returns the original message (also across the legacy route). With attachments (the caller's ready uploads on this turn) each is sent as its own media message before the text; the response is the first message. 409 TURN_VERSION_CONFLICT when expected_turn_version is not current (data: the current turn); 409 CONFLICT when the turn is closed or an attachment is not ready or too large.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Turn ID"
// @Param request body dto.TurnSendActionRequest true "Message"
// @Success 200 {object} response.Response[dto.MessagingMessage]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Failure 409 {object} dto.TurnVersionConflict
// @Router /api/v1/tenants/{tenantID}/turns/{id}/actions/send [post]
func (ctrl *MessagingCommandController) ActionSend(c *gin.Context) {
	var input dto.TurnSendActionRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.SendTurnMessage(c.Request.Context(), tenant, actor, c.Param("id"), types.TurnSendInput{ExpectedVersion: input.ExpectedTurnVersion, ClientMessageID: input.ClientMessageID, Text: input.Text, Attachments: input.Attachments})
	if err != nil {
		ctrl.actionError(c, err)
		return
	}
	ctrl.Success(c, httpmap.Message(*result))
}

// ActionTransfer
// @Summary Transfer a turn to an agent or to the team queue (agent action)
// @Description Exactly one of to_agent_id and to_team_id. The caller's own human agent claims the turn (409 when someone else holds it, unless the caller owns the tenant). Another human agent: the tenant owner or the current assignee. The inbox's bot agent: the assignee or the owner, from staff control only, and only while the bot is on (409 otherwise). The default team's queue (with reason, default staff_handoff): the assignee or the owner when someone holds the turn, any member otherwise; 409 when it already waits. Every transfer fences bot work (control generation) and cancels undispatched bot sends. 409 TURN_VERSION_CONFLICT when expected_turn_version is not current (data: the current turn).
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Turn ID"
// @Param request body dto.TurnTransferActionRequest true "Target"
// @Success 200 {object} response.Response[dto.MessagingTurn]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Failure 409 {object} dto.TurnVersionConflict
// @Router /api/v1/tenants/{tenantID}/turns/{id}/actions/transfer [post]
func (ctrl *MessagingCommandController) ActionTransfer(c *gin.Context) {
	var input dto.TurnTransferActionRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.TransferTurn(c.Request.Context(), tenant, actor, c.Param("id"), types.TurnTransferInput{ExpectedVersion: input.ExpectedTurnVersion, ToAgentID: input.ToAgentID, ToTeamID: input.ToTeamID, Reason: input.Reason})
	if err != nil {
		ctrl.actionError(c, err)
		return
	}
	ctrl.Success(c, httpmap.Turn(*result))
}

// ActionResolve
// @Summary Resolve a turn's needs-human flag (agent action)
// @Description The caller's active human agent must hold the turn under staff control. Restarts the 24-hour inactivity window and keeps staff control. 409 TURN_VERSION_CONFLICT when expected_turn_version is not current (data: the current turn); 409 CONFLICT when the turn is closed or does not need a person.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Turn ID"
// @Param request body dto.TurnActionRequest true "Turn version"
// @Success 200 {object} response.Response[dto.MessagingTurn]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Failure 409 {object} dto.TurnVersionConflict
// @Router /api/v1/tenants/{tenantID}/turns/{id}/actions/resolve [post]
func (ctrl *MessagingCommandController) ActionResolve(c *gin.Context) {
	var input dto.TurnActionRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.ResolveTurn(c.Request.Context(), tenant, actor, c.Param("id"), input.ExpectedTurnVersion)
	if err != nil {
		ctrl.actionError(c, err)
		return
	}
	ctrl.Success(c, httpmap.Turn(*result))
}

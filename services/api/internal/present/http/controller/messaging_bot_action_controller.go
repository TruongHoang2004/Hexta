package controller

import (
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
)

// The error body type documented below.
var _ apperrors.ErrorResponse

// Bot agent action endpoints (agent conversation P8a), served by the messaging command process only and authenticated
// with a bot token (middleware.BotAuthMiddleware), never a user session.

// BotSend
// @Summary Send a bot agent's candidate (bot action)
// @Description Bot token only (scoped to this tenant and one bot agent). The session must be an open bot session of a conversation whose agent is this bot agent, while the agent is enabled. Go applies the router's rules: a handoff candidate closes the bot's session (handed_off) and the conversation waits for the agent's team; script answers use the active script version's text; with review required (or a model-written answer outside the AI answer policy) a draft waits for staff; otherwise the reply is sent. request_id makes the call idempotent. 409 TURN_VERSION_CONFLICT when expected_turn_version is not current: drop the result.
// @Tags Bot actions
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Turn ID"
// @Param request body dto.BotSendActionRequest true "Candidate"
// @Success 200 {object} response.Response[dto.BotSendActionResponse]
// @Failure 400,401,403,404,503 {object} apperrors.ErrorResponse
// @Failure 409 {object} dto.TurnVersionConflict
// @Router /api/v1/bot/tenants/{tenantID}/turns/{id}/actions/send [post]
func (ctrl *MessagingCommandController) BotSend(c *gin.Context) {
	var input dto.BotSendActionRequest
	if !ctrl.bind(c, &input) {
		return
	}
	result, err := ctrl.messaging.BotSend(c.Request.Context(), c.Param("tenantID"), c.GetString(middleware.BotAgentKey), c.Param("id"), types.BotSendInput{
		ExpectedVersion: input.ExpectedTurnVersion, RequestID: input.RequestID, Route: input.Route, Source: input.Source,
		ScriptVersionID: input.ScriptVersionID, AIRunID: input.AIRunID, Text: input.Text, Reason: input.Reason, HandoffReason: input.HandoffReason,
		CitedSourceIDs: input.CitedSourceIDs, RequiresReview: input.RequiresReview, Simulated: input.Simulated, Router: input.Router,
		RouterFallbackReason: input.RouterFallbackReason, RouteProbability: input.RouteProbability, Confidence: input.Confidence,
		CustomerIntent: input.CustomerIntent, PlaybookHash: input.PlaybookHash, RuleIDs: input.RuleIDs,
		Usage: types.TokenUsage{InputTokens: input.InputTokens, OutputTokens: input.OutputTokens, CachedInputTokens: input.CachedInputTokens},
	})
	if err != nil {
		ctrl.actionError(c, err)
		return
	}
	ctrl.Success(c, dto.BotSendActionResponse{ProposalID: result.ProposalID, Status: result.Status, DraftMessageID: result.DraftMessageID,
		SentMessageID: result.SentMessageID, Reason: result.Reason, Turn: httpmap.Turn(result.Turn)})
}

// BotTransfer
// @Summary Hand a bot's conversation to its agent's team (bot action)
// @Description Bot token only. The session must be an open bot session of a conversation whose agent is this bot agent. The session closes (handed_off) with the bot's handover reason, its pending draft is dropped and its undispatched sends are cancelled; the conversation waits for a member of the agent's team. Returns the closed session. 409 TURN_VERSION_CONFLICT when expected_turn_version is not current.
// @Tags Bot actions
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Turn ID"
// @Param request body dto.BotTransferActionRequest true "Handoff"
// @Success 200 {object} response.Response[dto.MessagingTurn]
// @Failure 400,401,403,404,503 {object} apperrors.ErrorResponse
// @Failure 409 {object} dto.TurnVersionConflict
// @Router /api/v1/bot/tenants/{tenantID}/turns/{id}/actions/transfer [post]
func (ctrl *MessagingCommandController) BotTransfer(c *gin.Context) {
	var input dto.BotTransferActionRequest
	if !ctrl.bind(c, &input) {
		return
	}
	result, err := ctrl.messaging.BotHandoff(c.Request.Context(), c.Param("tenantID"), c.GetString(middleware.BotAgentKey), c.Param("id"), input.ExpectedTurnVersion, input.Reason)
	if err != nil {
		ctrl.actionError(c, err)
		return
	}
	ctrl.Success(c, httpmap.Turn(*result))
}

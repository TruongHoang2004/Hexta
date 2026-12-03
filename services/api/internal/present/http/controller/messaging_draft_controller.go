package controller

import (
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/httpmap"
	replymap "github.com/TruongHoang2004/Hexta/services/api/internal/mapper/reply/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Draft endpoints (agent conversation migration P6). A bot draft is the pending proposal's candidate; the legacy
// proposal send, discard and regenerate routes stay as wrappers over the same transitions.

func (ctrl *MessagingCommandController) draftID(c *gin.Context) bool {
	if _, err := uuid.Parse(c.Param("draftID")); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid draft ID"))
		return false
	}
	return true
}

// ApproveDraft
// @Summary Approve a pending draft: send it as-is or edited (agent action)
// @Description Omit text to send the draft unchanged. The caller acts as their active human agent. Only the assigned sale may approve on a staff-handled conversation; on a bot-handled conversation the approver claims it atomically with the send. The reply is sent as a new conversation message and the draft becomes approved. Retrying the same client_message_id returns the sent message (also across the legacy proposal send). 409 TURN_VERSION_CONFLICT when expected_turn_version is not current (data: the current turn); 409 CONFLICT when the draft is stale (conversation control changed after the bot wrote it), no longer pending, or the channel is not active.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param draftID path string true "Draft message ID"
// @Param request body dto.ApproveDraftRequest true "Approve"
// @Success 200 {object} response.Response[dto.MessagingMessage]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Failure 409 {object} dto.TurnVersionConflict
// @Router /api/v1/tenants/{tenantID}/drafts/{draftID}/approve [post]
func (ctrl *MessagingCommandController) ApproveDraft(c *gin.Context) {
	var input dto.ApproveDraftRequest
	if !ctrl.draftID(c) || !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.ApproveDraft(c.Request.Context(), tenant, actor, c.Param("draftID"), types.DraftApproveInput{ExpectedVersion: input.ExpectedTurnVersion, ClientMessageID: input.ClientMessageID, Text: input.Text})
	if err != nil {
		ctrl.actionError(c, err)
		return
	}
	ctrl.Success(c, httpmap.Message(*result))
}

// RejectDraft
// @Summary Reject a pending draft (agent action)
// @Description Nothing is sent. The caller acts as their active human agent: the assignee, the tenant owner, or any member while the conversation is unassigned. Stale drafts can be rejected. Returns the turn. 409 TURN_VERSION_CONFLICT when expected_turn_version is not current (data: the current turn); 409 CONFLICT when the draft is no longer pending.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param draftID path string true "Draft message ID"
// @Param request body dto.TurnActionRequest true "Turn version"
// @Success 200 {object} response.Response[dto.MessagingTurn]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Failure 409 {object} dto.TurnVersionConflict
// @Router /api/v1/tenants/{tenantID}/drafts/{draftID}/reject [post]
func (ctrl *MessagingCommandController) RejectDraft(c *gin.Context) {
	var input dto.TurnActionRequest
	if !ctrl.draftID(c) || !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.RejectDraft(c.Request.Context(), tenant, actor, c.Param("draftID"), input.ExpectedTurnVersion)
	if err != nil {
		ctrl.actionError(c, err)
		return
	}
	ctrl.Success(c, httpmap.Turn(*result))
}

// ActionAskBot
// @Summary Ask the bot for a new draft at the current conversation control (agent action ask_bot)
// @Description Answers the turn's newest customer message and replaces its live draft. The caller acts as their active human agent: any member on a bot-handled conversation, the assignee on a staff-handled one. A requested draft is never sent automatically and never changes control. Returns the routing job; poll the conversation for the draft. 409 TURN_VERSION_CONFLICT when expected_turn_version is not current (data: the current turn); 409 CONFLICT when the turn is closed, waits for staff, has no customer message, or the bot is off.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Turn ID"
// @Param request body dto.TurnActionRequest true "Turn version"
// @Success 200 {object} response.Response[dto.ReplyProposal]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Failure 409 {object} dto.TurnVersionConflict
// @Router /api/v1/tenants/{tenantID}/turns/{id}/actions/ask-bot [post]
func (ctrl *MessagingCommandController) ActionAskBot(c *gin.Context) {
	var input dto.TurnActionRequest
	if !ctrl.messagingResourceIDs(c) || !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.AskBot(c.Request.Context(), tenant, actor, c.Param("id"), input.ExpectedTurnVersion)
	if err != nil {
		ctrl.actionError(c, err)
		return
	}
	ctrl.Success(c, replymap.Proposal(types.ProposalView{Proposal: *result}))
}

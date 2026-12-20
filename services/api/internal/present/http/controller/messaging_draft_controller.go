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

// Draft endpoints (agent conversation migration P6; EPIC-013 R4). A bot draft is the candidate of a pending proposal,
// which names its session; approve, reject and ask-bot are session actions.

func (ctrl *MessagingCommandController) draftID(c *gin.Context) bool {
	if _, err := uuid.Parse(c.Param("draftID")); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid draft ID"))
		return false
	}
	return true
}

// ApproveDraft
// @Summary Approve a pending draft: send it as-is or edited (session action)
// @Description Omit text to send the draft unchanged. On a session the bot handles (the bot's own answer waits for review) a member of the conversation agent's team, or the tenant owner, may approve: approving takes the conversation over, so the bot's session closes (taken_over), a session opens for the approver and the reply is its first message. On a member's session (the member asked the bot for a draft) only that member approves. The response carries the sent message and the conversation after it; conversation.turn is the session the reply was sent in. Retrying the same client_message_id returns the sent message. 409 TURN_VERSION_CONFLICT when expected_turn_version is not the current version of the draft's session (data: the current session); 409 CONFLICT when the draft is stale (its session has closed), no longer pending, or the channel is not active.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param draftID path string true "Draft message ID"
// @Param request body dto.ApproveDraftRequest true "Approve"
// @Success 200 {object} response.Response[dto.DraftApproval]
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
	ctrl.Success(c, httpmap.DraftApproval(*result))
}

// RejectDraft
// @Summary Reject a pending draft (session action)
// @Description Nothing is sent. On a session the bot handles a member of the conversation agent's team, or the tenant owner, may reject; on a member's session that member or the owner. Returns the draft's session. 409 TURN_VERSION_CONFLICT when expected_turn_version is not the current version of the draft's session (data: the current session); 409 CONFLICT when the draft is no longer pending.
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
// @Summary Ask the bot for a new draft (session action ask-bot)
// @Description Answers the conversation's newest customer message and replaces the session's live draft. On a session the bot handles a member of the conversation agent's team, or the tenant owner, may ask; on a member's session that member. A requested draft is never sent automatically and never changes who handles the conversation. Returns the routing job; poll the conversation for the draft. 409 TURN_VERSION_CONFLICT when expected_turn_version is not current (data: the current session); 409 CONFLICT when the session is closed, the conversation has no customer message, its agent is a team agent, or the bot is off.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Session (turn) ID"
// @Param request body dto.TurnActionRequest true "Session version"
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

package controller

import (
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Conversation action endpoints (EPIC-013 R4, design section 6.1). Thread actions (claim, assign, return-to-bot) are
// addressed by conversation and carry expected_thread_version; session actions (send, transfer, and the draft actions
// and ask-bot in messaging_draft_controller.go) are addressed by session and carry expected_turn_version.

// actionError writes an action failure. A version conflict carries the current state as its data: the session for a
// turn version conflict, the conversation for a thread version conflict.
func (ctrl *MessagingCommandController) actionError(c *gin.Context, err *apperrors.Error) {
	switch data := err.Data.(type) {
	case types.MessagingTurn:
		err.Data = httpmap.Turn(data)
	case types.MessagingConversation:
		err.Data = httpmap.Conversation(data)
	default:
		err.Data = nil
	}
	ctrl.ErrorData(c, err)
}

func (ctrl *MessagingCommandController) conversationID(c *gin.Context) bool {
	if _, err := uuid.Parse(c.Param("id")); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid conversation ID"))
		return false
	}
	return true
}

// ThreadClaim
// @Summary Take a conversation: claim a waiting one, or take one over from the bot (thread action)
// @Description The caller becomes the handler of a new session. From state waiting the session simply opens; from state bot the bot's session closes first (taken_over), its unsent replies are cancelled and its pending draft is dropped. Only a member of the conversation agent's team, or the tenant owner, may. 409 THREAD_VERSION_CONFLICT when expected_thread_version is not current (data: the current conversation); 409 CONFLICT when a member already handles the conversation or it is idle (it starts again with the customer's next message).
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Conversation ID"
// @Param request body dto.ThreadActionRequest true "Conversation version"
// @Success 200 {object} response.Response[dto.MessagingConversation]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Failure 409 {object} dto.ThreadVersionConflict
// @Router /api/v1/tenants/{tenantID}/conversations/{id}/actions/claim [post]
func (ctrl *MessagingCommandController) ThreadClaim(c *gin.Context) {
	var input dto.ThreadActionRequest
	if !ctrl.conversationID(c) || !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.ClaimThread(c.Request.Context(), tenant, actor, c.Param("id"), input.ExpectedThreadVersion)
	if err != nil {
		ctrl.actionError(c, err)
		return
	}
	ctrl.Success(c, httpmap.Conversation(*result))
}

// ThreadAssign
// @Summary Assign a conversation to a member of its agent's team (thread action, owner only)
// @Description The member becomes the handler of a new session, from state waiting, bot or member: the session that was open closes first (the bot's with taken_over, another member's with reassigned). member_id must be a current tenant member in the conversation agent's team. 409 THREAD_VERSION_CONFLICT when expected_thread_version is not current (data: the current conversation); 409 CONFLICT when that member already handles the conversation or it is idle.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Conversation ID"
// @Param request body dto.ThreadAssignRequest true "Member"
// @Success 200 {object} response.Response[dto.MessagingConversation]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Failure 409 {object} dto.ThreadVersionConflict
// @Router /api/v1/tenants/{tenantID}/conversations/{id}/actions/assign [post]
func (ctrl *MessagingCommandController) ThreadAssign(c *gin.Context) {
	var input dto.ThreadAssignRequest
	if !ctrl.conversationID(c) || !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.AssignThread(c.Request.Context(), tenant, actor, c.Param("id"), types.ThreadAssignInput{ExpectedVersion: input.ExpectedThreadVersion, MemberID: input.MemberID})
	if err != nil {
		ctrl.actionError(c, err)
		return
	}
	ctrl.Success(c, httpmap.Conversation(*result))
}

// ThreadReturnToBot
// @Summary Return a conversation to its agent's bot (thread action)
// @Description A bot session opens; the bot answers the customer's next message. From state waiting (no session is open, so only the tenant owner may) or from state member (the handling member or the owner; the member's session closes with returned_to_bot). Only a conversation of a bot agent has a bot, and only while that bot agent is enabled (409 otherwise). 409 THREAD_VERSION_CONFLICT when expected_thread_version is not current (data: the current conversation); 409 CONFLICT when the conversation is idle or the bot already handles it.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Conversation ID"
// @Param request body dto.ThreadActionRequest true "Conversation version"
// @Success 200 {object} response.Response[dto.MessagingConversation]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Failure 409 {object} dto.ThreadVersionConflict
// @Router /api/v1/tenants/{tenantID}/conversations/{id}/actions/return-to-bot [post]
func (ctrl *MessagingCommandController) ThreadReturnToBot(c *gin.Context) {
	var input dto.ThreadActionRequest
	if !ctrl.conversationID(c) || !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.ReturnThreadToBot(c.Request.Context(), tenant, actor, c.Param("id"), input.ExpectedThreadVersion)
	if err != nil {
		ctrl.actionError(c, err)
		return
	}
	ctrl.Success(c, httpmap.Conversation(*result))
}

// ActionSend
// @Summary Send a channel reply as the session's handler (session action)
// @Description The caller must be the member who handles the open session; the conversation's channel connection must be active. Records the message as sending with a single-attempt delivery intent. Retrying the same client_message_id returns the original message. With attachments (the caller's ready uploads on this session) each is sent as its own media message before the text; the response is the first message. 409 TURN_VERSION_CONFLICT when expected_turn_version is not current (data: the current session); 409 CONFLICT when the session is closed or an attachment is not ready or too large.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Session (turn) ID"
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
// @Summary Hand a member's session on: release it to the team, or return it to the bot (session action)
// @Description The member's session closes. to team: the conversation waits for a member of its agent's team, with reason (default staff_handoff). to bot: a bot session opens (a bot agent's conversation only, and only while the bot agent is enabled; 409 otherwise). The handling member or the tenant owner may. A session the bot handles is not transferred by people: take it over with the thread action claim. 409 TURN_VERSION_CONFLICT when expected_turn_version is not current (data: the current session); 409 CONFLICT when the session is closed or is the bot's.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Session (turn) ID"
// @Param request body dto.TurnTransferActionRequest true "Target"
// @Success 200 {object} response.Response[dto.MessagingConversation]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Failure 409 {object} dto.TurnVersionConflict
// @Router /api/v1/tenants/{tenantID}/turns/{id}/actions/transfer [post]
func (ctrl *MessagingCommandController) ActionTransfer(c *gin.Context) {
	var input dto.TurnTransferActionRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.TransferTurn(c.Request.Context(), tenant, actor, c.Param("id"), types.TurnTransferInput{ExpectedVersion: input.ExpectedTurnVersion, To: input.To, Reason: input.Reason})
	if err != nil {
		ctrl.actionError(c, err)
		return
	}
	ctrl.Success(c, httpmap.Conversation(*result))
}

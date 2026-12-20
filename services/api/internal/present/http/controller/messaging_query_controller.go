package controller

import (
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/messaging/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

type MessagingQueryController struct {
	*baseController
	messaging *service.MessagingQueryService
}

func NewMessagingQueryController(validate *validator.Validate, s *service.MessagingQueryService) *MessagingQueryController {
	return &MessagingQueryController{NewBaseController(validate), s}
}
func (ctrl *MessagingQueryController) query(c *gin.Context) (types.MessagingQuery, bool) {
	input := dto.MessagingQuery{Limit: 20}
	if !ctrl.messagingResourceIDs(c) {
		return types.MessagingQuery{}, false
	}
	if err := c.ShouldBindQuery(&input); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid query"))
		return types.MessagingQuery{}, false
	}
	if err := ctrl.ValidateRequest(c.Request.Context(), input); err != nil {
		ctrl.ErrorData(c, err)
		return types.MessagingQuery{}, false
	}
	return types.MessagingQuery{Cursor: input.Cursor, Filter: input.Filter, AgentID: input.AgentID, Sort: input.Sort, Limit: input.Limit}, true
}

// List
// @Summary List tenant conversations with their state and latest session
// @Description One row per conversation (a customer on a connection with one agent), from the conversation read model. Requires current active tenant membership.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param cursor query string false "next_cursor of the previous page"
// @Param limit query int false "Page size (1-100, default 20)"
// @Param filter query string false "all (default; includes idle conversations), waiting (waits for a member of its agent's team), mine (the caller handles it), bot (the bot handles it) or review (a bot answer waits for staff review); every filter but all lists engaged conversations only" Enums(all, mine, waiting, bot, review)
// @Param agent_id query string false "Only this agent's conversations (agent UUID)"
// @Param sort query string false "newest (default) or priority: review waiting, waiting for a member, mine, bot, other members', idle; newest first within each" Enums(newest, priority)
// @Success 200 {object} response.Response[dto.MessagingPage]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/conversations [get]
func (ctrl *MessagingQueryController) List(c *gin.Context) {
	input, ok := ctrl.query(c)
	if !ok {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.Conversations(c.Request.Context(), tenant, actor, input)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Page(result))
}

// Sessions
// @Summary List a conversation's sessions newest first
// @Description A session (stored as a turn) is a stretch of the conversation handled by one handler, the agent's bot or one team member, from open to close. Items carry the session (handler, close cause, handoff reason, outcome, note), its range of message numbers (first_seq, last_seq), message count, first message ID and the orders created from Desk during the session. Messages numbered between two sessions arrived while the conversation waited for a member. Requires current active tenant membership.
// @Tags Messaging
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Conversation (thread) ID"
// @Param cursor query string false "UUID cursor (next_cursor of the previous page)"
// @Param limit query int false "Page size (1-100, default 20)"
// @Success 200 {object} response.Response[dto.MessagingSessionPage]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/conversations/{id}/sessions [get]
func (ctrl *MessagingQueryController) Sessions(c *gin.Context) {
	input := dto.MessagingSessionQuery{Limit: 20}
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	if err := c.ShouldBindQuery(&input); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid query"))
		return
	}
	if err := ctrl.ValidateRequest(c.Request.Context(), input); err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.Sessions(c.Request.Context(), tenant, actor, c.Param("id"), types.MessagingQuery{Cursor: input.Cursor, Limit: input.Limit})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Sessions(result))
}

// Summary
// @Summary Count conversations that need a person
// @Description Tenant-wide Desk notification state for polling, from the conversation read model: waiting_staff_count counts conversations waiting for a member of their agent's team, review_pending_count bot answers waiting for staff review. Requires current active tenant membership.
// @Tags Messaging
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} response.Response[dto.MessagingSummary]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/conversations/summary [get]
func (ctrl *MessagingQueryController) Summary(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.Summary(c.Request.Context(), tenant, actor)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Summary(result))
}

// Detail
// @Summary Read a conversation with its message history
// @Description The conversation (thread state and latest session, null when it never had one), its messages newest first by thread_seq, the latest session's live bot proposals and the conversation's agent. Requires current active tenant membership.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Conversation (thread) ID"
// @Param cursor query string false "UUID cursor"
// @Param limit query int false "Page size (1-100, default 20)"
// @Success 200 {object} response.Response[dto.MessagingDetail]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/conversations/{id}/messages [get]
func (ctrl *MessagingQueryController) Detail(c *gin.Context) {
	input, ok := ctrl.query(c)
	if !ok {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.Detail(c.Request.Context(), tenant, actor, c.Param("id"), input)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Detail(result))
}

// Attachment
// @Summary Read the status of an upload on a session
// @Description The uploader only. URLs are present once the attachment is ready.
// @Tags Messaging
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Turn ID"
// @Param mediaID path string true "Attachment (media) ID"
// @Success 200 {object} response.Response[dto.MessageAttachment]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/turns/{id}/attachments/{mediaID} [get]
func (ctrl *MessagingQueryController) Attachment(c *gin.Context) {
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.Attachment(c.Request.Context(), tenant, actor, c.Param("id"), c.Param("mediaID"))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Attachment(result))
}

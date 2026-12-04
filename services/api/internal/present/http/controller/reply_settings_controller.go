package controller

import (
	"net/http"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/reply/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

type ReplySettingsController struct {
	*baseController
	settings *service.ReplySettingsService
}

func NewReplySettingsController(validate *validator.Validate, settings *service.ReplySettingsService) *ReplySettingsController {
	return &ReplySettingsController{NewBaseController(validate), settings}
}

// GetReplyMode
// @Summary Read the tenant's bot reply mode
// @Description Active tenant membership required. reply_mode is off (the default), suggest or auto_send. auto_send_answers is the owner's opt-in to automatic AI answers; ai_answers reports the staff review results it requires. configured=false means the owner never saved a mode; reply_mode then reads as off and new conversations wait for staff. reply_mode is derived from the default inbox's routing rule (see PUT inboxes/{id}): off when its first agent is not an active bot, suggest when the bot's replies need review, auto_send otherwise.
// @Tags Messaging
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} response.Response[dto.ReplySettingsResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/settings/reply-mode [get]
func (ctrl *ReplySettingsController) GetReplyMode(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.settings.Get(c.Request.Context(), tenant, actor)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Settings(result))
}

// UpdateReplyMode
// @Summary Change the tenant's bot reply mode
// @Description Tenant owner only. off: the bot never runs; new conversations wait for staff, and a customer message on a conversation still under bot handling hands it to staff (reason bot_off). suggest: the bot proposes and a sale sends. auto_send: while a conversation is under bot handling the bot sends script answers and clarifying questions itself; AI-written answers wait for staff review unless auto_send_answers is on. auto_send_answers=true (auto_send only) also lets the bot send AI answers that are grounded in cited tenant knowledge, routed by Jev and confident enough, once ai_answers.ready (409 otherwise), up to a daily limit; any other mode turns it off. auto_send_written_answers=true (same rules) also lets the bot send its own written answers, including answers built on live tools, when they cite tenant knowledge, are routed by Jev and are confident enough; an answer in which a contact was masked always waits for staff. With suggest or auto_send new conversations start under bot handling. expected_version is the version last read (0 before the first save); a stale version is 409. A mode change never moves existing conversations and never sends existing proposals. The mode is written to the default inbox and its bot agent (the routing rule every conversation decision reads) in the same transaction.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.UpdateReplySettingsRequest true "Reply mode"
// @Success 200 {object} response.Response[dto.ReplySettingsResponse]
// @Failure 400,401,403,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/settings/reply-mode [put]
func (ctrl *ReplySettingsController) UpdateReplyMode(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	var input dto.UpdateReplySettingsRequest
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
	result, err := ctrl.settings.Update(c.Request.Context(), tenant, actor, types.ReplySettingsUpdate{Mode: input.ReplyMode, ExpectedVersion: input.ExpectedVersion, AutoSendAnswers: input.AutoSendAnswers, AutoSendWrittenAnswers: input.AutoSendWrittenAnswers})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Settings(result))
}

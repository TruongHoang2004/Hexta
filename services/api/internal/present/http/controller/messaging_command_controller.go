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
	"net/http"
)

type MessagingCommandController struct {
	*baseController
	messaging *service.MessagingCommandService
}

func NewMessagingCommandController(validate *validator.Validate, s *service.MessagingCommandService) *MessagingCommandController {
	return &MessagingCommandController{NewBaseController(validate), s}
}
func (ctrl *MessagingCommandController) bind(c *gin.Context, input any) bool {
	if !ctrl.messagingResourceIDs(c) {
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32*1024)
	if err := c.ShouldBindJSON(input); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid JSON request"))
		return false
	}
	// Requests whose service trims input normalize first, so validation bounds apply to the stored value.
	if normalizer, ok := input.(interface{ Normalize() }); ok {
		normalizer.Normalize()
	}
	if err := ctrl.ValidateRequest(c.Request.Context(), input); err != nil {
		ctrl.ErrorData(c, err)
		return false
	}
	return true
}

// Inbound
// @Summary Create a clearly simulated customer message
// @Description Simulator only; no real provider sending. Requires current active tenant membership.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.MessagingInboundRequest true "Command"
// @Success 200 {object} response.Response[dto.MessagingMessage]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/simulator/messages [post]
func (ctrl *MessagingCommandController) Inbound(c *gin.Context) {
	var input dto.MessagingInboundRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.Inbound(c.Request.Context(), tenant, actor, types.MessagingInbound{ExternalKey: input.ExternalKey, DisplayName: input.DisplayName, Body: input.Body, RequestKey: input.RequestKey})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Message(*result))
}

// Send
// @Summary Save a simulated reply as the session's handler
// @Description Simulator conversations only; no real provider sending. The caller must be the member who handles the open session; expected_version and context_revision are the session's.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Session (turn) ID"
// @Param request body dto.MessagingSendRequest true "Command"
// @Success 200 {object} response.Response[dto.MessagingMessage]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/turns/{id}/send-simulation [post]
func (ctrl *MessagingCommandController) Send(c *gin.Context) {
	var input dto.MessagingSendRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.SendSimulation(c.Request.Context(), tenant, actor, c.Param("id"), types.MessagingCommand{ExpectedVersion: input.ExpectedVersion, ContextRevision: input.ContextRevision, Body: input.Body, RequestKey: input.RequestKey})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Message(*result))
}

// CloseSession
// @Summary Close the open session before its inactivity expiry
// @Description The member who handles the open session, or the tenant owner (any open session, the bot's included), closes it with a required outcome and an optional note (at most 1000 characters). Closing works like expiry: the conversation goes idle, the live bot proposal is dropped, sends not yet dispatched are cancelled and history is kept. The customer's next message starts the conversation again with its agent. 403 for other members; 409 when the session changed or is already closed.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Turn (session) ID"
// @Param request body dto.MessagingSessionRequest true "Outcome, note and expected version"
// @Success 200 {object} response.Response[dto.MessagingTurn]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/turns/{id}/close [post]
func (ctrl *MessagingCommandController) CloseSession(c *gin.Context) {
	var input dto.MessagingSessionRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.CloseSession(c.Request.Context(), tenant, actor, c.Param("id"), types.SessionInput{ExpectedVersion: input.ExpectedVersion, Outcome: input.Outcome, Note: input.Note})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Turn(*result))
}

// UpdateSessionOutcome
// @Summary Record or edit a closed session's outcome and note
// @Description The tenant owner or the member who handled the session sets the outcome (required) and note (at most 1000 characters) of a closed session, including an expired one. The session stays closed. 403 for other members; 409 when the session is open or changed.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Turn (session) ID"
// @Param request body dto.MessagingSessionRequest true "Outcome, note and expected version"
// @Success 200 {object} response.Response[dto.MessagingTurn]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/turns/{id}/outcome [post]
func (ctrl *MessagingCommandController) UpdateSessionOutcome(c *gin.Context) {
	var input dto.MessagingSessionRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.UpdateSessionOutcome(c.Request.Context(), tenant, actor, c.Param("id"), types.SessionInput{ExpectedVersion: input.ExpectedVersion, Outcome: input.Outcome, Note: input.Note})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Turn(*result))
}

// CreateAttachment
// @Summary Start uploading a file to send on a session
// @Description The member who handles the open session only. Returns a presigned PUT (15 minutes) for exactly size_bytes; then call complete. A retry with the same client_upload_id returns the same attachment.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Turn ID"
// @Param request body dto.CreateAttachmentRequest true "File"
// @Success 200 {object} response.Response[dto.AttachmentUpload]
// @Failure 400,401,403,404,413,503 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/turns/{id}/attachments [post]
func (ctrl *MessagingCommandController) CreateAttachment(c *gin.Context) {
	var input dto.CreateAttachmentRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.CreateAttachment(c.Request.Context(), tenant, actor, c.Param("id"), types.AttachmentUploadInput{Filename: input.Filename, ContentType: input.ContentType, SizeBytes: input.SizeBytes, ClientUploadID: input.ClientUploadID})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.AttachmentUpload(result))
}

// CompleteAttachment
// @Summary Finish an upload and start processing it
// @Description The uploader only. Checks the stored size and queues processing; poll the attachment until ready before sending it.
// @Tags Messaging
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Turn ID"
// @Param mediaID path string true "Attachment (media) ID"
// @Success 200 {object} response.Response[dto.MessageAttachment]
// @Failure 400,401,403,404,409,503 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/turns/{id}/attachments/{mediaID}/complete [post]
func (ctrl *MessagingCommandController) CompleteAttachment(c *gin.Context) {
	tenant, actor := salesScope(c)
	result, err := ctrl.messaging.CompleteAttachment(c.Request.Context(), tenant, actor, c.Param("id"), c.Param("mediaID"))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Attachment(result))
}

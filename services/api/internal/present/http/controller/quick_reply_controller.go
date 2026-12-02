package controller

import (
	"net/http"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/quickreply/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// quickReplyMaxRequestBytes bounds a quick reply body: 80 + 2000 characters of at most 4 bytes each, plus JSON
// framing and surrounding whitespace that is trimmed later.
const quickReplyMaxRequestBytes = 32 * 1024

type QuickReplyController struct {
	*baseController
	quickReplies *service.QuickReplyService
}

func NewQuickReplyController(validate *validator.Validate, quickReplies *service.QuickReplyService) *QuickReplyController {
	return &QuickReplyController{NewBaseController(validate), quickReplies}
}

func (ctrl *QuickReplyController) body(c *gin.Context, input any) bool {
	if !ctrl.messagingResourceIDs(c) {
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, quickReplyMaxRequestBytes)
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

// ListQuickReplies
// @Summary List the tenant's quick replies
// @Description Active tenant membership required. Every quick reply of the tenant (at most 200), ordered by title (case-insensitive) then id.
// @Tags QuickReplies
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} response.Response[dto.QuickRepliesResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/quick-replies [get]
func (ctrl *QuickReplyController) ListQuickReplies(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.quickReplies.List(c.Request.Context(), tenant, actor)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.QuickReplies(result))
}

// CreateQuickReply
// @Summary Add a quick reply
// @Description Tenant owner only. title 1-80 and body 1-2000 characters after trimming. Titles are unique per tenant case-insensitively (409 on a duplicate); a tenant keeps at most 200 quick replies (409 when full).
// @Tags QuickReplies
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.CreateQuickReplyRequest true "Quick reply"
// @Success 201 {object} response.Response[dto.QuickReply]
// @Failure 400,401,403,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/quick-replies [post]
func (ctrl *QuickReplyController) CreateQuickReply(c *gin.Context) {
	var input dto.CreateQuickReplyRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.quickReplies.Create(c.Request.Context(), tenant, actor, types.QuickReplyInput{Title: input.Title, Body: input.Body})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	c.JSON(http.StatusCreated, response.NewSuccessResponse(httpmap.QuickReply(*result), nil))
}

// UpdateQuickReply
// @Summary Edit a quick reply
// @Description Tenant owner only. title 1-80 and body 1-2000 characters after trimming. expected_version is the version last read; a stale version or a duplicate title is 409. Saving unchanged content keeps the version.
// @Tags QuickReplies
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Quick reply ID"
// @Param request body dto.UpdateQuickReplyRequest true "Quick reply"
// @Success 200 {object} response.Response[dto.QuickReply]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/quick-replies/{id} [put]
func (ctrl *QuickReplyController) UpdateQuickReply(c *gin.Context) {
	var input dto.UpdateQuickReplyRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.quickReplies.Update(c.Request.Context(), tenant, actor, c.Param("id"), types.QuickReplyInput{Title: input.Title, Body: input.Body, ExpectedVersion: input.ExpectedVersion})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.QuickReply(*result))
}

// DeleteQuickReply
// @Summary Delete a quick reply
// @Description Tenant owner only. expected_version is the version last read; a stale version is 409.
// @Tags QuickReplies
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Quick reply ID"
// @Param expected_version query int true "Version last read"
// @Success 204 "Deleted"
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/quick-replies/{id} [delete]
func (ctrl *QuickReplyController) DeleteQuickReply(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	var query dto.QuickReplyDeleteQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid query"))
		return
	}
	if err := ctrl.ValidateRequest(c.Request.Context(), query); err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	tenant, actor := salesScope(c)
	if err := ctrl.quickReplies.Delete(c.Request.Context(), tenant, actor, c.Param("id"), query.ExpectedVersion); err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

package controller

import (
	"net/http"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/aiinstructions/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// aiInstructionsMaxRequestBytes bounds the request body: 2000 characters of at most 4 bytes each (or a 6-byte JSON
// escape), plus JSON framing and surrounding whitespace that is trimmed later.
const aiInstructionsMaxRequestBytes = 32 * 1024

type AIInstructionsController struct {
	*baseController
	instructions *service.AIInstructionsService
}

func NewAIInstructionsController(validate *validator.Validate, instructions *service.AIInstructionsService) *AIInstructionsController {
	return &AIInstructionsController{NewBaseController(validate), instructions}
}

// GetAIInstructions
// @Summary Read the tenant's AI instructions
// @Description Active tenant membership required. The tenant owner's instructions for the AI that drafts replies (tone, how to address customers, greetings and closings, emphasis). version 0 with empty instructions and a null updated_at means the owner never saved any.
// @Tags Messaging
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} response.Response[dto.AIInstructionsResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/settings/ai-instructions [get]
func (ctrl *AIInstructionsController) GetAIInstructions(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.instructions.Get(c.Request.Context(), tenant, actor)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Instructions(result))
}

// UpdateAIInstructions
// @Summary Change the tenant's AI instructions
// @Description Tenant owner only. instructions is trimmed and must be at most 2000 characters, without control characters other than newline and tab and without curly braces; an empty string clears it. The instructions only shape the wording of AI-drafted replies: they never change prices, policies, facts or which replies are sent. expected_version is the version last read (0 before the first save); a stale version is 409. Saving unchanged instructions keeps the version.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.UpdateAIInstructionsRequest true "AI instructions"
// @Success 200 {object} response.Response[dto.AIInstructionsResponse]
// @Failure 400,401,403,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/settings/ai-instructions [put]
func (ctrl *AIInstructionsController) UpdateAIInstructions(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	var input dto.UpdateAIInstructionsRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, aiInstructionsMaxRequestBytes)
	if err := c.ShouldBindJSON(&input); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid JSON request"))
		return
	}
	if err := ctrl.ValidateRequest(c.Request.Context(), input); err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.instructions.Update(c.Request.Context(), tenant, actor, types.AIInstructionsUpdate{Instructions: *input.Instructions, ExpectedVersion: input.ExpectedVersion})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Instructions(result))
}

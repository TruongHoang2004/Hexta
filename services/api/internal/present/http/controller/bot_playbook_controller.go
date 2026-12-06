package controller

import (
	"net/http"

	"github.com/google/uuid"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/playbook/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// botPlaybookMaxRequestBytes bounds a draft body: persona and rules (about 40000 characters at up to 6 bytes each).
const botPlaybookMaxRequestBytes = 256 * 1024

type BotPlaybookController struct {
	*baseController
	playbooks *service.BotPlaybookService
}

func NewBotPlaybookController(validate *validator.Validate, playbooks *service.BotPlaybookService) *BotPlaybookController {
	return &BotPlaybookController{NewBaseController(validate), playbooks}
}

// bind reads a bounded JSON body into input and validates it.
func (ctrl *BotPlaybookController) bind(c *gin.Context, input any) bool {
	if !ctrl.messagingResourceIDs(c) {
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, botPlaybookMaxRequestBytes)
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

func (ctrl *BotPlaybookController) reply(c *gin.Context, result types.Playbook, err *apperrors.Error) {
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Playbook(result))
}

// GetBotPlaybook
// @Summary Read an AI bot's playbook
// @Description Active tenant membership required. The bot's persona and style: the published version it answers with (null: the tenant AI instructions apply) and the unpublished draft. version 0 means the playbook was never changed. Only an AI bot has a playbook (400 otherwise).
// @Tags Messaging
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Bot ID"
// @Success 200 {object} response.Response[dto.BotPlaybookResponse]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots/{id}/playbook [get]
func (ctrl *BotPlaybookController) GetBotPlaybook(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.playbooks.Get(c.Request.Context(), tenant, actor, c.Param("id"))
	ctrl.reply(c, result, err)
}

// SaveBotPlaybookDraft
// @Summary Save an AI bot's playbook draft
// @Description Tenant owner only. Replaces the draft (created when there is none); customers never see a draft. Texts are trimmed, without control characters other than newline and tab and without curly braces; limits: pronouns 30, greeting/closing 300, do/don't 10 items of 200, instructions 4000, 8 examples (customer 300, reply 600). The playbook shapes wording only: it never changes prices, policies, facts or which replies are sent. A stale expected_version is 409; unchanged content keeps the version.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Bot ID"
// @Param request body dto.SavePlaybookDraftRequest true "Draft"
// @Success 200 {object} response.Response[dto.BotPlaybookResponse]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots/{id}/playbook/draft [put]
func (ctrl *BotPlaybookController) SaveBotPlaybookDraft(c *gin.Context) {
	var input dto.SavePlaybookDraftRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.playbooks.SaveDraft(c.Request.Context(), tenant, actor, c.Param("id"),
		types.PlaybookDraftInput{Content: httpmap.Content(*input.Content), ExpectedVersion: input.ExpectedVersion})
	ctrl.reply(c, result, err)
}

// PublishBotPlaybook
// @Summary Publish an AI bot's playbook draft
// @Description Tenant owner only. The draft becomes the version the bot answers with from its next reply. 400 without a draft; a stale expected_version is 409.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Bot ID"
// @Param request body dto.PlaybookVersionRequest true "Expected version"
// @Success 200 {object} response.Response[dto.BotPlaybookResponse]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots/{id}/playbook/publish [post]
func (ctrl *BotPlaybookController) PublishBotPlaybook(c *gin.Context) {
	var input dto.PlaybookVersionRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.playbooks.PublishDraft(c.Request.Context(), tenant, actor, c.Param("id"), input.ExpectedVersion)
	ctrl.reply(c, result, err)
}

// RestoreBotPlaybookVersion
// @Summary Copy a published playbook version into the draft
// @Description Tenant owner only. The copy still has to be published. A stale expected_version is 409.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Bot ID"
// @Param versionID path string true "Playbook version ID"
// @Param request body dto.PlaybookVersionRequest true "Expected version"
// @Success 200 {object} response.Response[dto.BotPlaybookResponse]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots/{id}/playbook/versions/{versionID}/restore [post]
func (ctrl *BotPlaybookController) RestoreBotPlaybookVersion(c *gin.Context) {
	var input dto.PlaybookVersionRequest
	if !ctrl.bind(c, &input) {
		return
	}
	if _, err := uuid.Parse(c.Param("versionID")); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid resource ID"))
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.playbooks.RestoreVersion(c.Request.Context(), tenant, actor, c.Param("id"), c.Param("versionID"), input.ExpectedVersion)
	ctrl.reply(c, result, err)
}

// ListBotPlaybookPresets
// @Summary List Hexta's starting playbooks
// @Description Active tenant membership required (checked by the tenant middleware). Ready-made persona and style settings the owner copies into a bot's draft.
// @Tags Messaging
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} response.Response[[]dto.PlaybookPresetResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bot-playbook-presets [get]
func (ctrl *BotPlaybookController) ListBotPlaybookPresets(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	ctrl.Success(c, httpmap.Presets(ctrl.playbooks.Presets()))
}

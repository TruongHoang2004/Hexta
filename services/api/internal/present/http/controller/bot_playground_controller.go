package controller

import (
	"net/http"
	"strconv"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/playbook/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
)

// botPlaygroundMaxRequestBytes bounds a playground or test case body (20 messages of 1000 characters, 6 bytes each).
const botPlaygroundMaxRequestBytes = 192 * 1024

type BotPlaygroundController struct {
	*baseController
	playground *service.BotPlaygroundService
}

func NewBotPlaygroundController(validate *validator.Validate, playground *service.BotPlaygroundService) *BotPlaygroundController {
	return &BotPlaygroundController{NewBaseController(validate), playground}
}

func (ctrl *BotPlaygroundController) bind(c *gin.Context, input any) bool {
	if !ctrl.messagingResourceIDs(c) {
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, botPlaygroundMaxRequestBytes)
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

// RunBotPlayground
// @Summary Try a message on an AI bot's playbook
// @Description Tenant owner only. Shows what the bot would do for one sample message (after earlier sample messages) with the draft (default; the published version when there is no draft) or the published playbook: route, text, customer intent, whether it would wait for review and which rules applied. Nothing is sent or stored. It calls the AI service's preview, which has no live tools (stock, orders); each workspace gets a limited number of previews per 10 minutes (429).
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Bot ID"
// @Param request body dto.PlaygroundRequest true "Sample"
// @Success 200 {object} response.Response[dto.PlaygroundResultResponse]
// @Failure 400,401,403,404,429 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots/{id}/playground [post]
func (ctrl *BotPlaygroundController) RunBotPlayground(c *gin.Context) {
	var input dto.PlaygroundRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.playground.Run(c.Request.Context(), tenant, actor, c.Param("id"),
		types.PlaygroundInput{Which: input.Which, Conversation: httpmap.PlaygroundTurns(input.Conversation), Message: input.Message})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.PlaygroundResult(result))
}

// ListBotTests
// @Summary List an AI bot's test cases
// @Description Active tenant membership required. At most 10 sample conversations with what the shop expects the bot to do.
// @Tags Messaging
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Bot ID"
// @Success 200 {object} response.Response[dto.BotTestCaseListResponse]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots/{id}/tests [get]
func (ctrl *BotPlaygroundController) ListBotTests(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.playground.ListTests(c.Request.Context(), tenant, actor, c.Param("id"))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.TestCases(result))
}

func (ctrl *BotPlaygroundController) save(c *gin.Context, testID string) {
	var input dto.SaveBotTestCaseRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.playground.SaveTest(c.Request.Context(), tenant, actor, c.Param("id"), testID, input.Name, httpmap.TestContent(*input.Content), input.ExpectedVersion)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.TestCase(result))
}

// CreateBotTest
// @Summary Add a test case to an AI bot
// @Description Tenant owner only. A sample conversation (at most 20 earlier messages), the customer's latest message and at least one expectation (route, intent, phrases the reply must or must not contain, a rule that must apply). A bot has at most 10 test cases.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Bot ID"
// @Param request body dto.SaveBotTestCaseRequest true "Test case"
// @Success 200 {object} response.Response[dto.BotTestCaseResponse]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots/{id}/tests [post]
func (ctrl *BotPlaygroundController) CreateBotTest(c *gin.Context) { ctrl.save(c, "") }

// UpdateBotTest
// @Summary Replace a test case
// @Description Tenant owner only. expected_version is the case's version last read; a stale version is 409.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Bot ID"
// @Param testID path string true "Test case ID"
// @Param request body dto.SaveBotTestCaseRequest true "Test case"
// @Success 200 {object} response.Response[dto.BotTestCaseResponse]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots/{id}/tests/{testID} [put]
func (ctrl *BotPlaygroundController) UpdateBotTest(c *gin.Context) {
	if _, err := uuid.Parse(c.Param("testID")); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid resource ID"))
		return
	}
	ctrl.save(c, c.Param("testID"))
}

// DeleteBotTest
// @Summary Delete a test case
// @Description Tenant owner only. expected_version (query) is the case's version last read; a stale version is 409.
// @Tags Messaging
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Bot ID"
// @Param testID path string true "Test case ID"
// @Param expected_version query int true "Version last read"
// @Success 200 {object} response.Response[dto.BotTestCaseListResponse]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots/{id}/tests/{testID} [delete]
func (ctrl *BotPlaygroundController) DeleteBotTest(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	version, parseErr := strconv.ParseInt(c.Query("expected_version"), 10, 64)
	if parseErr != nil || version < 1 {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("positive expected_version required"))
		return
	}
	tenant, actor := salesScope(c)
	if err := ctrl.playground.DeleteTest(c.Request.Context(), tenant, actor, c.Param("id"), c.Param("testID"), version); err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	result, err := ctrl.playground.ListTests(c.Request.Context(), tenant, actor, c.Param("id"))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.TestCases(result))
}

// RunBotTests
// @Summary Run an AI bot's test cases
// @Description Tenant owner only. Runs every test case on the draft (default) or the published playbook without sending anything and reports each case. A run in which every case passes records the content as tested, which automatic AI answers need (a failing run of the recorded content clears it). Cases that reach the AI use the playground's preview and its per-workspace limit (a case that hits it fails). The request can take a minute or two.
// @Tags Messaging
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Bot ID"
// @Param request body dto.RunBotTestsRequest true "Version to test"
// @Success 200 {object} response.Response[dto.BotTestRunResponse]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/bots/{id}/tests/run [post]
func (ctrl *BotPlaygroundController) RunBotTests(c *gin.Context) {
	var input dto.RunBotTestsRequest
	if !ctrl.bind(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.playground.RunTests(c.Request.Context(), tenant, actor, c.Param("id"), input.Which)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.TestRun(result))
}

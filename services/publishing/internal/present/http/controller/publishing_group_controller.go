package controller

import (
	"net/http"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/mapper/publishing/httpmap"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/present/http/dto"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// publishingGroupMaxRequestBytes bounds a group document: 200 channel IDs and 200 members.
const publishingGroupMaxRequestBytes = 128 * 1024

type PublishingGroupController struct {
	*baseController
	groups *service.PublishingGroupService
}

func NewPublishingGroupController(validate *validator.Validate, groups *service.PublishingGroupService) *PublishingGroupController {
	return &PublishingGroupController{NewBaseController(validate), groups}
}

func (ctrl *PublishingGroupController) body(c *gin.Context, input *dto.SavePublishingGroupRequest) bool {
	if !ctrl.messagingResourceIDs(c) {
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, publishingGroupMaxRequestBytes)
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

// ListPublishingGroups
// @Summary List channel groups
// @Description Active tenant membership required. Owners and admins get the groups and publishable channels; others get can_manage=false and empty lists.
// @Tags Publishing
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} response.Response[dto.PublishingGroupsResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/groups [get]
func (ctrl *PublishingGroupController) ListPublishingGroups(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	manageable, groups, channels, err := ctrl.groups.Groups(c.Request.Context(), tenant, actor)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Groups(manageable, groups, channels))
}

// CreatePublishingGroup
// @Summary Add a channel group
// @Description Tenant owner or admin. Names are unique per tenant case-insensitively; at most 50 groups.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.SavePublishingGroupRequest true "Channel group"
// @Success 201 {object} response.Response[dto.PublishingGroup]
// @Failure 400,401,403,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/groups [post]
func (ctrl *PublishingGroupController) CreatePublishingGroup(c *gin.Context) {
	var input dto.SavePublishingGroupRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.groups.Create(c.Request.Context(), tenant, actor, httpmap.Input(input))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	c.JSON(http.StatusCreated, response.NewSuccessResponse(httpmap.Group(*result), nil))
}

// UpdatePublishingGroup
// @Summary Replace a channel group
// @Description Tenant owner or admin. expected_version is the version last read; a stale version is 409.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Channel group ID"
// @Param request body dto.SavePublishingGroupRequest true "Channel group"
// @Success 200 {object} response.Response[dto.PublishingGroup]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/groups/{id} [put]
func (ctrl *PublishingGroupController) UpdatePublishingGroup(c *gin.Context) {
	var input dto.SavePublishingGroupRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.groups.Update(c.Request.Context(), tenant, actor, c.Param("id"), httpmap.Input(input))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Group(*result))
}

// DeletePublishingGroup
// @Summary Delete a channel group
// @Description Tenant owner or admin. expected_version is the version last read; a stale version is 409.
// @Tags Publishing
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Channel group ID"
// @Param expected_version query int true "Version last read"
// @Success 204 "Deleted"
// @Failure 400,401,403,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/groups/{id} [delete]
func (ctrl *PublishingGroupController) DeletePublishingGroup(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	var query dto.PublishingGroupDeleteQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid query"))
		return
	}
	if err := ctrl.ValidateRequest(c.Request.Context(), query); err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	tenant, actor := salesScope(c)
	if err := ctrl.groups.Delete(c.Request.Context(), tenant, actor, c.Param("id"), query.ExpectedVersion); err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// PublishingAccess
// @Summary What the caller may publish where
// @Description Active tenant membership required. Channels the caller can see with their role; empty while publishing is off.
// @Tags Publishing
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Success 200 {object} response.Response[dto.PublishingAccessResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/access [get]
func (ctrl *PublishingGroupController) PublishingAccess(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.groups.Access(c.Request.Context(), tenant, actor)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Access(result))
}

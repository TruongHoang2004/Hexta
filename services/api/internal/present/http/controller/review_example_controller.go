package controller

import (
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/mapper/knowledge/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
	_ "github.com/TruongHoang2004/Hexta/services/api/internal/present/http/response"
	"github.com/gin-gonic/gin"
)

func (ctrl *KnowledgeController) query(c *gin.Context, input any) bool {
	if !ctrl.messagingResourceIDs(c) {
		return false
	}
	if err := c.ShouldBindQuery(input); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid query"))
		return false
	}
	if err := ctrl.ValidateRequest(c.Request.Context(), input); err != nil {
		ctrl.ErrorData(c, err)
		return false
	}
	return true
}

// ListReviewExamples
// @Summary List the bot's review examples
// @Description Active tenant membership required. Every AI answer or clarifying question staff sent unedited, edited then sent, or discarded becomes an example the answer model reads as guidance (owner decision 2026-12-04). Texts are masked of customer data (name, order numbers, phones, emails). outcome filters by decision; sort newest (default) or priority (high first, then newest). can_manage is true for the tenant owner.
// @Tags Knowledge
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param outcome query string false "sent, edited or discarded"
// @Param sort query string false "newest or priority"
// @Param page query int false "Page"
// @Param size query int false "Page size (1-100)"
// @Success 200 {object} response.Response[dto.ReviewExamplesResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/review-examples [get]
func (ctrl *KnowledgeController) ListReviewExamples(c *gin.Context) {
	var query dto.ReviewExamplesQuery
	if !ctrl.query(c, &query) {
		return
	}
	tenant, actor := salesScope(c)
	page, size := salesPage(c)
	result, err := ctrl.knowledge.ListReviewExamples(c.Request.Context(), tenant, actor, types.ReviewExampleQuery{Outcome: query.Outcome, Sort: query.Sort, Page: page, Size: size})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.ReviewExamples(result, page, size))
}

// UpdateReviewExample
// @Summary Set a review example's priority
// @Description Tenant owner only. priority 0 (low), 1 (normal) or 2 (high); higher examples are shown to the answer model first and low ones only when nothing else matches. expected_revision is the revision last read; a stale revision is 409.
// @Tags Knowledge
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Review example ID"
// @Param request body dto.UpdateReviewExampleRequest true "Priority"
// @Success 200 {object} response.Response[dto.ReviewExample]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/review-examples/{id} [patch]
func (ctrl *KnowledgeController) UpdateReviewExample(c *gin.Context) {
	var input dto.UpdateReviewExampleRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.knowledge.UpdateReviewExamplePriority(c.Request.Context(), tenant, actor, c.Param("id"), *input.Priority, input.ExpectedRevision)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.ReviewExample(*result))
}

// DeleteReviewExample
// @Summary Delete a review example
// @Description Tenant owner only. expected_revision is the revision last read; a stale revision is 409. The bot stops using the example once the deletion is synced.
// @Tags Knowledge
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Review example ID"
// @Param expected_revision query int true "Revision last read"
// @Success 200 {object} response.Response[dto.KnowledgeDocumentDeletedResponse]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/review-examples/{id} [delete]
func (ctrl *KnowledgeController) DeleteReviewExample(c *gin.Context) {
	var query dto.ReviewExampleDeleteQuery
	if !ctrl.query(c, &query) {
		return
	}
	tenant, actor := salesScope(c)
	id := c.Param("id")
	if err := ctrl.knowledge.DeleteReviewExample(c.Request.Context(), tenant, actor, id, query.ExpectedRevision); err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, dto.KnowledgeDocumentDeletedResponse{ID: id, Deleted: true})
}

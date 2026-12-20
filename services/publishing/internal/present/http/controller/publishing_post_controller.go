package controller

import (
	"net/http"
	"strconv"
	"strings"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/mapper/publishing/httpmap"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/present/http/dto"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/present/http/response"
	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
)

// postMaxRequestBytes fits 63206 characters of at most 4 bytes, or a 500-post review.
const postMaxRequestBytes = 300 * 1024

type PublishingPostController struct {
	*baseController
	posts *service.PublishingPostService
}

func NewPublishingPostController(validate *validator.Validate, posts *service.PublishingPostService) *PublishingPostController {
	return &PublishingPostController{NewBaseController(validate), posts}
}

func (ctrl *PublishingPostController) body(c *gin.Context, input any) bool {
	if !ctrl.messagingResourceIDs(c) {
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, postMaxRequestBytes)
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

// ListPosts
// @Summary List posts
// @Description Posts on channels the caller can see, latest scheduled first (unscheduled before them), at most 500. from/to are RFC 3339 and bound scheduled_at.
// @Tags Publishing
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param channel_id query string false "Channel ID"
// @Param status query string false "Status"
// @Param from query string false "From"
// @Param to query string false "To (exclusive)"
// @Success 200 {object} response.Response[dto.PostsResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/posts [get]
func (ctrl *PublishingPostController) ListPosts(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	var query dto.ListPostsQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid query"))
		return
	}
	if err := ctrl.ValidateRequest(c.Request.Context(), query); err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.List(c.Request.Context(), tenant, actor, query.ChannelID, query.Status, query.From, query.To)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Posts(result))
}

// GetPost
// @Summary Read a post
// @Description A post on a channel the caller cannot see is 404.
// @Tags Publishing
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Post ID"
// @Success 200 {object} response.Response[dto.Post]
// @Failure 400,401,403,404 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/posts/{id} [get]
func (ctrl *PublishingPostController) GetPost(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.Get(c.Request.Context(), tenant, actor, c.Param("id"))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Post(*result))
}

// CreatePost
// @Summary Create posts
// @Description One post per channel, all or none. Editors on channels needing approval get pending_approval. Repeating client_request_id returns the same posts.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.CreatePostRequest true "Request"
// @Success 201 {object} response.Response[dto.PostsResponse]
// @Failure 400,401,403,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/posts [post]
func (ctrl *PublishingPostController) CreatePost(c *gin.Context) {
	var input dto.CreatePostRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.Create(c.Request.Context(), tenant, actor, service.NewPost{ChannelIDs: input.ChannelIDs, Content: input.Content, LinkURL: input.LinkURL,
		Intent: input.Intent, ClientRequestID: input.ClientRequestID, ScheduledAt: input.ScheduledAt, PublishNow: input.PublishNow, MediaIDs: input.MediaIDs, Reel: input.Reel,
		LibraryItemID: input.LibraryItemID, ArchiveItem: input.ArchiveItem})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	c.JSON(http.StatusCreated, response.NewSuccessResponse(httpmap.Posts(result), nil))
}

// EditPost
// @Summary Edit a post
// @Description Changed content loses its approval. Posts that are publishing, published or cancelled cannot be edited.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Post ID"
// @Param request body dto.EditPostRequest true "Request"
// @Success 200 {object} response.Response[dto.Post]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/posts/{id} [put]
func (ctrl *PublishingPostController) EditPost(c *gin.Context) {
	var input dto.EditPostRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.Edit(c.Request.Context(), tenant, actor, service.PostVersion{ID: c.Param("id"), Version: input.ExpectedVersion}, input.Content, input.LinkURL, input.MediaIDs, input.Reel, input.ScheduledAt)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Post(*result))
}

// SubmitPost
// @Summary Submit a draft or rejected post
// @Description Goes to pending_approval, or scheduled when the caller may publish directly.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Post ID"
// @Param request body dto.PostVersionRequest true "Request"
// @Success 200 {object} response.Response[dto.Post]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/posts/{id}/submit [post]
func (ctrl *PublishingPostController) SubmitPost(c *gin.Context) {
	var input dto.PostVersionRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.Submit(c.Request.Context(), tenant, actor, service.PostVersion{ID: c.Param("id"), Version: input.ExpectedVersion})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Post(*result))
}

// CancelPost
// @Summary Cancel a post
// @Description Only posts with nothing in flight.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Post ID"
// @Param request body dto.PostVersionRequest true "Request"
// @Success 200 {object} response.Response[dto.Post]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/posts/{id}/cancel [post]
func (ctrl *PublishingPostController) CancelPost(c *gin.Context) {
	var input dto.PostVersionRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.Cancel(c.Request.Context(), tenant, actor, service.PostVersion{ID: c.Param("id"), Version: input.ExpectedVersion})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Post(*result))
}

// ReviewPosts
// @Summary Approve or reject posts
// @Description Approver or manager on every post. All or none.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.ReviewPostsRequest true "Request"
// @Success 200 {object} response.Response[dto.PostsResponse]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/posts/review [post]
func (ctrl *PublishingPostController) ReviewPosts(c *gin.Context) {
	var input dto.ReviewPostsRequest
	if !ctrl.body(c, &input) {
		return
	}
	targets := make([]service.PostVersion, len(input.Items))
	for i, item := range input.Items {
		targets[i] = service.PostVersion{ID: item.ID, Version: item.ExpectedVersion}
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.Review(c.Request.Context(), tenant, actor, targets, input.Decision == "approve", input.Note)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Posts(result))
}

// PublishPost
// @Summary Publish a post now
// @Description For a draft, rejected, scheduled or failed post. An approval of the current content is kept; otherwise approval rules apply.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Post ID"
// @Param request body dto.PostVersionRequest true "Request"
// @Success 200 {object} response.Response[dto.Post]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/posts/{id}/publish [post]
func (ctrl *PublishingPostController) PublishPost(c *gin.Context) {
	var input dto.PostVersionRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.PublishNow(c.Request.Context(), tenant, actor, service.PostVersion{ID: c.Param("id"), Version: input.ExpectedVersion})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Post(*result))
}

// ResolvePost
// @Summary Resolve an unknown outcome
// @Description After checking the platform, record whether an unknown post exists. Needs a role that may publish directly.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Post ID"
// @Param request body dto.ResolvePostRequest true "Request"
// @Success 200 {object} response.Response[dto.Post]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/posts/{id}/resolve [post]
func (ctrl *PublishingPostController) ResolvePost(c *gin.Context) {
	var input dto.ResolvePostRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.Resolve(c.Request.Context(), tenant, actor, service.PostVersion{ID: c.Param("id"), Version: input.ExpectedVersion}, input.Outcome == "published", input.ExternalPostID)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Post(*result))
}

// CreatePhoto
// @Summary Upload an image or video for a post
// @Description Presigns a PUT for one image (at most 10 MB) or video (at most 100 MB). PUT the bytes, then complete.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.CreatePhotoRequest true "Request"
// @Success 201 {object} response.Response[dto.PhotoUpload]
// @Failure 400,401,403,413,503 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/media [post]
func (ctrl *PublishingPostController) CreatePhoto(c *gin.Context) {
	var input dto.CreatePhotoRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.CreatePhoto(c.Request.Context(), tenant, actor, types.AttachmentUploadInput{Filename: input.Filename,
		ContentType: input.ContentType, SizeBytes: input.SizeBytes, ClientUploadID: input.ClientUploadID})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	c.JSON(http.StatusCreated, response.NewSuccessResponse(httpmap.PhotoUpload(result), nil))
}

// CompletePhoto
// @Summary Complete a photo upload
// @Tags Publishing
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Photo ID"
// @Success 200 {object} response.Response[dto.Photo]
// @Failure 400,401,403,404,409,503 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/media/{id}/complete [post]
func (ctrl *PublishingPostController) CompletePhoto(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.CompletePhoto(c.Request.Context(), tenant, actor, c.Param("id"))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Photo(result))
}

// ListPhotos
// @Summary Read photo thumbnails
// @Description Own uploads and photos of visible posts; other IDs are left out. URLs are short-lived.
// @Tags Publishing
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param ids query string true "Comma-separated photo IDs, at most 100"
// @Success 200 {object} response.Response[dto.PhotosResponse]
// @Failure 400,401,403,503 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/media [get]
func (ctrl *PublishingPostController) ListPhotos(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.Photos(c.Request.Context(), tenant, actor, strings.Split(c.Query("ids"), ","))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Photos(result))
}

// ListLibrary
// @Summary List library items
// @Description Items the caller can see, most recently changed first, at most 200.
// @Tags Publishing
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param archived query bool false "Archived items"
// @Param q query string false "Search title and text"
// @Success 200 {object} response.Response[dto.LibraryItemsResponse]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/library [get]
func (ctrl *PublishingPostController) ListLibrary(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.Library(c.Request.Context(), tenant, actor, c.Query("archived") == "true", c.Query("q"))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.LibraryItems(result))
}

// CreateLibraryItem
// @Summary Save a library item
// @Tags Publishing
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.SaveLibraryItemRequest true "Request"
// @Success 201 {object} response.Response[dto.LibraryItem]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/library [post]
func (ctrl *PublishingPostController) CreateLibraryItem(c *gin.Context) {
	var input dto.SaveLibraryItemRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.CreateLibraryItem(c.Request.Context(), tenant, actor, httpmap.LibraryInput(input))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	c.JSON(http.StatusCreated, response.NewSuccessResponse(httpmap.LibraryItem(*result), nil))
}

// UpdateLibraryItem
// @Summary Edit a library item
// @Description Posts already made from it do not change.
// @Tags Publishing
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Item ID"
// @Param request body dto.SaveLibraryItemRequest true "Request"
// @Success 200 {object} response.Response[dto.LibraryItem]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/library/{id} [put]
func (ctrl *PublishingPostController) UpdateLibraryItem(c *gin.Context) {
	var input dto.SaveLibraryItemRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.UpdateLibraryItem(c.Request.Context(), tenant, actor, c.Param("id"), input.ExpectedVersion, httpmap.LibraryInput(input))
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.LibraryItem(*result))
}

// RestoreLibraryItem
// @Summary Restore an archived item
// @Tags Publishing
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Item ID"
// @Param request body dto.PostVersionRequest true "Request"
// @Success 200 {object} response.Response[dto.LibraryItem]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/library/{id}/restore [post]
func (ctrl *PublishingPostController) RestoreLibraryItem(c *gin.Context) {
	var input dto.PostVersionRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.RestoreLibraryItem(c.Request.Context(), tenant, actor, c.Param("id"), input.ExpectedVersion)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.LibraryItem(*result))
}

// DeleteLibraryItem
// @Summary Delete a library item
// @Description Posts made from it stay.
// @Tags Publishing
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param id path string true "Item ID"
// @Param expected_version query int true "Version"
// @Success 204
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/library/{id} [delete]
func (ctrl *PublishingPostController) DeleteLibraryItem(c *gin.Context) {
	if !ctrl.messagingResourceIDs(c) {
		return
	}
	version, parseErr := strconv.ParseInt(c.Query("expected_version"), 10, 64)
	if parseErr != nil || version < 1 {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("expected_version required"))
		return
	}
	tenant, actor := salesScope(c)
	if err := ctrl.posts.DeleteLibraryItem(c.Request.Context(), tenant, actor, c.Param("id"), version); err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// bulkMaxRequestBytes bounds 100 items of text.
const bulkMaxRequestBytes = 2 << 20

func (ctrl *PublishingPostController) bulk(c *gin.Context) (service.BulkRequest, bool) {
	var input dto.BulkPostsRequest
	if !ctrl.messagingResourceIDs(c) {
		return service.BulkRequest{}, false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bulkMaxRequestBytes)
	if err := c.ShouldBindJSON(&input); err != nil {
		ctrl.ErrorData(c, apperrors.ErrBadRequest(c.Request.Context()).SetDetail("invalid JSON request"))
		return service.BulkRequest{}, false
	}
	if err := ctrl.ValidateRequest(c.Request.Context(), input); err != nil {
		ctrl.ErrorData(c, err)
		return service.BulkRequest{}, false
	}
	result := service.BulkRequest{ChannelIDs: input.ChannelIDs, Plan: httpmap.Plan(input.Plan), Intent: input.Intent, ClientRequestID: input.ClientRequestID}
	for _, item := range input.Items {
		result.Items = append(result.Items, service.BulkItem{Content: item.Content, LinkURL: item.LinkURL, MediaIDs: item.MediaIDs, Reel: item.Reel,
			LibraryItemID: item.LibraryItemID, ScheduledAt: item.ScheduledAt})
	}
	return result, true
}

// PreviewBulk
// @Summary Preview bulk schedule times
// @Description Saves nothing.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.BulkPostsRequest true "Request"
// @Success 200 {object} response.Response[dto.BulkPreviewResponse]
// @Failure 400,401,403 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/posts/bulk/preview [post]
func (ctrl *PublishingPostController) PreviewBulk(c *gin.Context) {
	input, ok := ctrl.bulk(c)
	if !ok {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.PreviewBulk(c.Request.Context(), tenant, actor, input)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, httpmap.Preview(result, len(input.ChannelIDs)))
}

// CreateBulk
// @Summary Create posts in bulk
// @Description Every item on every channel, at most 500 posts, all or none.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.BulkPostsRequest true "Request"
// @Success 201 {object} response.Response[dto.PostsResponse]
// @Failure 400,401,403,404,409 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/posts/bulk [post]
func (ctrl *PublishingPostController) CreateBulk(c *gin.Context) {
	input, ok := ctrl.bulk(c)
	if !ok {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.CreateBulk(c.Request.Context(), tenant, actor, input)
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	c.JSON(http.StatusCreated, response.NewSuccessResponse(httpmap.Posts(result), nil))
}

// SuggestCaption
// @Summary Suggest post text with AI
// @Description Saves and publishes nothing; the caller decides whether to use the text.
// @Tags Publishing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param tenantID path string true "Tenant ID"
// @Param request body dto.CaptionRequest true "Request"
// @Success 200 {object} response.Response[dto.Caption]
// @Failure 400,401,403,503 {object} apperrors.ErrorResponse
// @Router /api/v1/tenants/{tenantID}/publishing/captions [post]
func (ctrl *PublishingPostController) SuggestCaption(c *gin.Context) {
	var input dto.CaptionRequest
	if !ctrl.body(c, &input) {
		return
	}
	tenant, actor := salesScope(c)
	result, err := ctrl.posts.Caption(c.Request.Context(), tenant, actor, types.CaptionRequest{Brief: input.Brief, Draft: input.Draft, Tone: input.Tone, Language: input.Language})
	if err != nil {
		ctrl.ErrorData(c, err)
		return
	}
	ctrl.Success(c, dto.Caption{Text: result.Text, Simulated: result.Simulated})
}

package dto

import "time"

type Post struct {
	ID          string     `json:"id"`
	ChannelID   string     `json:"channel_id"`
	BatchID     string     `json:"batch_id,omitempty"`
	Content     string     `json:"content"`
	LinkURL     string     `json:"link_url,omitempty"`
	MediaIDs    []string   `json:"media_ids,omitempty"`
	MediaKind   string     `json:"media_kind,omitempty" enums:"image,video"`
	Reel        bool       `json:"reel,omitempty"`
	Status      string     `json:"status" enums:"draft,pending_approval,rejected,scheduled,publishing,processing,published,failed,unknown,cancelled"`
	ScheduledAt *time.Time `json:"scheduled_at,omitempty"`
	Version     int64      `json:"version"`
	CreatedBy   string     `json:"created_by"`
	ReviewedBy  string     `json:"reviewed_by,omitempty"`
	ReviewNote  string     `json:"review_note,omitempty"`
	ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
	// ExternalPostID is the platform's post, once published.
	ExternalPostID string `json:"external_post_id,omitempty"`
	ErrorCategory  string `json:"error_category,omitempty"`
	ErrorCode      string `json:"error_code,omitempty"`
	// RetryAt is when a failed attempt will be tried again.
	RetryAt *time.Time `json:"retry_at,omitempty"`
}

type PostsResponse struct {
	Items []Post `json:"items"`
}

type ListPostsQuery struct {
	ChannelID string     `form:"channel_id" validate:"omitempty,uuid"`
	Status    string     `form:"status" validate:"omitempty,oneof=draft pending_approval rejected scheduled publishing processing published failed unknown cancelled"`
	From      *time.Time `form:"from" time_format:"2006-01-02T15:04:05Z07:00"`
	To        *time.Time `form:"to" time_format:"2006-01-02T15:04:05Z07:00"`
}

type CreatePostRequest struct {
	ChannelIDs  []string   `json:"channel_ids" validate:"required,min=1,max=50,dive,uuid"`
	Content     string     `json:"content"`
	LinkURL     string     `json:"link_url"`
	Intent      string     `json:"intent" validate:"required,oneof=draft schedule submit" enums:"draft,schedule,submit"`
	ScheduledAt *time.Time `json:"scheduled_at"`
	PublishNow  bool       `json:"publish_now"`
	MediaIDs    []string   `json:"media_ids" validate:"max=10,dive,uuid"`
	Reel        bool       `json:"reel"`
	// ClientRequestID makes a retried create return the first result.
	ClientRequestID string `json:"client_request_id" validate:"required,uuid"`
	// LibraryItemID is the item this content was copied from.
	LibraryItemID string `json:"library_item_id" validate:"omitempty,uuid"`
	// ArchiveItem archives that item once a copy is published.
	ArchiveItem bool `json:"archive_item"`
}

type EditPostRequest struct {
	Content         string     `json:"content"`
	LinkURL         string     `json:"link_url"`
	MediaIDs        []string   `json:"media_ids" validate:"max=10,dive,uuid"`
	Reel            bool       `json:"reel"`
	ScheduledAt     *time.Time `json:"scheduled_at"`
	ExpectedVersion int64      `json:"expected_version" validate:"required,min=1"`
}

type PostVersionRequest struct {
	ExpectedVersion int64 `json:"expected_version" validate:"required,min=1"`
}

type ResolvePostRequest struct {
	ExpectedVersion int64  `json:"expected_version" validate:"required,min=1"`
	Outcome         string `json:"outcome" validate:"required,oneof=published not_published" enums:"published,not_published"`
	ExternalPostID  string `json:"external_post_id" validate:"max=255"`
}

type ReviewPostItem struct {
	ID              string `json:"id" validate:"required,uuid"`
	ExpectedVersion int64  `json:"expected_version" validate:"required,min=1"`
}

type ReviewPostsRequest struct {
	Items    []ReviewPostItem `json:"items" validate:"required,min=1,max=500,dive"`
	Decision string           `json:"decision" validate:"required,oneof=approve reject" enums:"approve,reject"`
	Note     string           `json:"note"`
}

type CreatePhotoRequest struct {
	Filename    string `json:"filename" validate:"required"`
	ContentType string `json:"content_type" validate:"required"`
	SizeBytes   int64  `json:"size_bytes" validate:"required,min=1"`
	// ClientUploadID makes a retried request return the same upload.
	ClientUploadID string `json:"client_upload_id" validate:"required,uuid"`
}

type PhotoUpload struct {
	MediaID    string            `json:"media_id"`
	PutURL     string            `json:"put_url"`
	PutHeaders map[string]string `json:"put_headers"`
	ExpiresAt  time.Time         `json:"expires_at"`
}

type Photo struct {
	MediaID string `json:"media_id"`
	Status  string `json:"status"`
	URL     string `json:"url,omitempty"`
}

type PhotosResponse struct {
	Items []Photo `json:"items"`
}

type LibraryItem struct {
	ID              string     `json:"id"`
	ChannelID       string     `json:"channel_id,omitempty"`
	Title           string     `json:"title"`
	Content         string     `json:"content"`
	LinkURL         string     `json:"link_url,omitempty"`
	MediaIDs        []string   `json:"media_ids,omitempty"`
	MediaKind       string     `json:"media_kind,omitempty" enums:"image,video"`
	Reel            bool       `json:"reel,omitempty"`
	PublishCount    int        `json:"publish_count"`
	LastPublishedAt *time.Time `json:"last_published_at,omitempty"`
	ArchivedAt      *time.Time `json:"archived_at,omitempty"`
	Version         int64      `json:"version"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type LibraryItemsResponse struct {
	Items []LibraryItem `json:"items"`
}

type SaveLibraryItemRequest struct {
	ChannelID string   `json:"channel_id" validate:"omitempty,uuid"`
	Title     string   `json:"title"`
	Content   string   `json:"content"`
	LinkURL   string   `json:"link_url"`
	MediaIDs  []string `json:"media_ids" validate:"max=10,dive,uuid"`
	Reel      bool     `json:"reel"`
	// ExpectedVersion is required when updating.
	ExpectedVersion int64 `json:"expected_version" validate:"min=0"`
}

type SchedulePlan struct {
	StartDate      string   `json:"start_date"`
	Timezone       string   `json:"timezone"`
	TimeSlots      []string `json:"time_slots" validate:"max=12"`
	Weekdays       []int    `json:"weekdays" validate:"max=7"`
	MinGapMinutes  int      `json:"min_gap_minutes"`
	AvoidConflicts bool     `json:"avoid_conflicts"`
}

type BulkPostItem struct {
	Content       string     `json:"content"`
	LinkURL       string     `json:"link_url"`
	MediaIDs      []string   `json:"media_ids" validate:"max=10,dive,uuid"`
	Reel          bool       `json:"reel"`
	LibraryItemID string     `json:"library_item_id" validate:"omitempty,uuid"`
	ScheduledAt   *time.Time `json:"scheduled_at"`
}

type BulkPostsRequest struct {
	ChannelIDs []string       `json:"channel_ids" validate:"required,min=1,max=50,dive,uuid"`
	Items      []BulkPostItem `json:"items" validate:"required,min=1,max=100,dive"`
	Plan       *SchedulePlan  `json:"plan"`
	Intent     string         `json:"intent" validate:"required,oneof=draft schedule" enums:"draft,schedule"`
	// ClientRequestID is required to create; a retried create returns the first result.
	ClientRequestID string `json:"client_request_id" validate:"omitempty,uuid"`
}

type PlannedTime struct {
	Index       int       `json:"index"`
	ScheduledAt time.Time `json:"scheduled_at"`
	Explicit    bool      `json:"explicit"`
	Note        string    `json:"note,omitempty" enums:"conflicts_skipped,past_time"`
	Skipped     int       `json:"skipped,omitempty"`
}

type BulkPreviewResponse struct {
	Items      []PlannedTime `json:"items"`
	TotalPosts int           `json:"total_posts"`
}

type CaptionRequest struct {
	Brief    string `json:"brief"`
	Draft    string `json:"draft"`
	Tone     string `json:"tone"`
	Language string `json:"language" validate:"omitempty,oneof=vi en" enums:"vi,en"`
}

type Caption struct {
	Text      string `json:"text"`
	Simulated bool   `json:"simulated"`
}

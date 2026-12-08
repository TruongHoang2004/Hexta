package dto

import "time"

type Post struct {
	ID          string     `json:"id"`
	ChannelID   string     `json:"channel_id"`
	BatchID     string     `json:"batch_id,omitempty"`
	Content     string     `json:"content"`
	LinkURL     string     `json:"link_url,omitempty"`
	Status      string     `json:"status" enums:"draft,pending_approval,rejected,scheduled,publishing,processing,published,failed,unknown,cancelled"`
	ScheduledAt *time.Time `json:"scheduled_at,omitempty"`
	Version     int64      `json:"version"`
	CreatedBy   string     `json:"created_by"`
	ReviewedBy  string     `json:"reviewed_by,omitempty"`
	ReviewNote  string     `json:"review_note,omitempty"`
	ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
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
	// ClientRequestID makes a retried create return the first result.
	ClientRequestID string `json:"client_request_id" validate:"required,uuid"`
}

type EditPostRequest struct {
	Content         string     `json:"content"`
	LinkURL         string     `json:"link_url"`
	ScheduledAt     *time.Time `json:"scheduled_at"`
	ExpectedVersion int64      `json:"expected_version" validate:"required,min=1"`
}

type PostVersionRequest struct {
	ExpectedVersion int64 `json:"expected_version" validate:"required,min=1"`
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

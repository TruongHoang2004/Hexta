package dto

import "time"

// QuickReply is an owner-managed canned reply staff insert into a conversation.
type QuickReply struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// QuickRepliesResponse lists every quick reply of the tenant, ordered by title (case-insensitive) then id.
type QuickRepliesResponse struct {
	Items []QuickReply `json:"items"`
}

// CreateQuickReplyRequest adds a quick reply. The service enforces the limits after trimming (title 1-80, body
// 1-2000 characters); the request body itself is size-bounded by the controller.
type CreateQuickReplyRequest struct {
	Title string `json:"title" validate:"required"`
	Body  string `json:"body" validate:"required"`
}

// UpdateQuickReplyRequest rewrites a quick reply; expected_version is the version last read.
type UpdateQuickReplyRequest struct {
	Title           string `json:"title" validate:"required"`
	Body            string `json:"body" validate:"required"`
	ExpectedVersion int64  `json:"expected_version" validate:"min=1"`
}

// QuickReplyDeleteQuery carries the version last read.
type QuickReplyDeleteQuery struct {
	ExpectedVersion int64 `form:"expected_version" validate:"min=1"`
}

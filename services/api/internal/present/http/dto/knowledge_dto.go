package dto

import "time"

// KnowledgeDocument is an owner-managed business document (FAQ, policy) the bot may answer from. sync_state is the
// AI knowledge sync status: pending (waiting to be indexed), done (indexed), failed (rejected; sync_error holds the
// reason code) or empty when no sync was ever recorded.
type KnowledgeDocument struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Tags      []string  `json:"tags"`
	Version   int64     `json:"version"`
	SyncState string    `json:"sync_state" enums:"pending,done,failed"`
	SyncError string    `json:"sync_error,omitempty"`
	CreatedBy string    `json:"created_by"`
	UpdatedBy string    `json:"updated_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// KnowledgeDocumentsResponse is one page of documents, newest change first. can_manage is true for the tenant
// owner, the only member who may create, edit or delete documents.
type KnowledgeDocumentsResponse struct {
	Items     []KnowledgeDocument `json:"items"`
	Total     int64               `json:"total"`
	Page      int                 `json:"page"`
	Size      int                 `json:"size"`
	CanManage bool                `json:"can_manage"`
}

// CreateKnowledgeDocumentRequest adds a document. Length limits count characters after trimming.
// tags (at most 10, each at most 100 characters; case and spacing are ignored when matching) limit the document to
// bots whose playbook names one of them; without tags every bot may use it.
type CreateKnowledgeDocumentRequest struct {
	Title string   `json:"title" validate:"required,max=200"`
	Body  string   `json:"body" validate:"required,max=20000"`
	Tags  []string `json:"tags" validate:"omitempty,max=10,dive,max=100"`
}

// UpdateKnowledgeDocumentRequest rewrites a document; expected_version is the version last read.
type UpdateKnowledgeDocumentRequest struct {
	Title           string   `json:"title" validate:"required,max=200"`
	Body            string   `json:"body" validate:"required,max=20000"`
	Tags            []string `json:"tags" validate:"omitempty,max=10,dive,max=100"`
	ExpectedVersion int64    `json:"expected_version" validate:"min=1"`
}

// KnowledgeTagsResponse lists the tags a bot playbook can limit knowledge to: product categories and document tags
// of the tenant, sorted, one spelling per tag.
type KnowledgeTagsResponse struct {
	Tags []string `json:"tags"`
}

// KnowledgeDocumentDeleteQuery carries the version last read.
type KnowledgeDocumentDeleteQuery struct {
	ExpectedVersion int64 `form:"expected_version" validate:"min=1"`
}

// KnowledgeDocumentDeletedResponse confirms a deletion.
type KnowledgeDocumentDeletedResponse struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

// ReviewExample is a staff review of an AI answer the bot learns from (owner decision 2026-12-04). Texts are masked
// of customer data. outcome: sent (unedited), edited (edited then sent) or discarded. priority: 0 low, 1 normal,
// 2 high; higher examples are shown to the answer model first. revision is the optimistic version for changes.
type ReviewExample struct {
	ID         string    `json:"id"`
	Outcome    string    `json:"outcome" enums:"sent,edited,discarded"`
	Question   string    `json:"question"`
	AIText     string    `json:"ai_text"`
	FinalText  string    `json:"final_text,omitempty"`
	Priority   int       `json:"priority" enums:"0,1,2"`
	ReviewedBy string    `json:"reviewed_by"`
	Revision   int64     `json:"revision"`
	SyncState  string    `json:"sync_state" enums:"pending,done,failed"`
	SyncError  string    `json:"sync_error,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// ReviewExamplesResponse is one page of review examples; can_manage is true for the tenant owner.
type ReviewExamplesResponse struct {
	Items     []ReviewExample `json:"items"`
	Total     int64           `json:"total"`
	Page      int             `json:"page"`
	Size      int             `json:"size"`
	CanManage bool            `json:"can_manage"`
}

// ReviewExamplesQuery filters by outcome and sorts newest first or by priority.
type ReviewExamplesQuery struct {
	Outcome string `form:"outcome" validate:"omitempty,oneof=sent edited discarded"`
	Sort    string `form:"sort" validate:"omitempty,oneof=newest priority"`
}

// UpdateReviewExampleRequest sets an example's priority; expected_revision is the revision last read.
type UpdateReviewExampleRequest struct {
	Priority         *int  `json:"priority" validate:"required,min=0,max=2"`
	ExpectedRevision int64 `json:"expected_revision" validate:"min=1"`
}

// ReviewExampleDeleteQuery carries the revision last read.
type ReviewExampleDeleteQuery struct {
	ExpectedRevision int64 `form:"expected_revision" validate:"min=1"`
}

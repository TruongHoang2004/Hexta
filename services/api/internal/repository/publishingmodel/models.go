// Package publishingmodel holds the publishing table rows.
package publishingmodel

import "time"

type Group struct {
	ID              string
	TenantID        string
	Name            string
	NameKey         string
	RequireApproval bool
	Version         int64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (Group) TableName() string { return "publishing_groups" }

type GroupChannel struct {
	TenantID  string
	GroupID   string
	ChannelID string
}

func (GroupChannel) TableName() string { return "publishing_group_channels" }

type Post struct {
	ID               string
	TenantID         string
	ChannelID        string
	BatchID          *string
	ClientRequestID  *string
	Content          string
	LinkURL          string
	MediaKind        string
	Reel             bool
	Status           string
	ScheduledAt      *time.Time
	Version          int64
	ContentRevision  int64
	ApprovedRevision int64
	CreatedBy        string
	ScheduledBy      string
	ReviewedBy       string
	ReviewNote       string
	ReviewedAt       *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
	AttemptID        *string
	ExternalPostID   string
	ErrorCategory    string
	ErrorCode        string
	RetryCount       int
	RetryAt          *time.Time
	LibraryItemID    *string
	ArchiveItem      bool
	BulkIndex        int
}

func (Post) TableName() string { return "publishing_posts" }

type Review struct {
	ID         string
	TenantID   string
	PostID     string
	ReviewerID string
	Decision   string
	Note       string
	Revision   int64
	CreatedAt  time.Time
}

func (Review) TableName() string { return "publishing_reviews" }

type GroupMember struct {
	TenantID string
	GroupID  string
	UserID   string
	Role     string
}

func (GroupMember) TableName() string { return "publishing_group_members" }

type Attempt struct {
	ID             string
	TenantID       string
	PostID         string
	Status         string
	ErrorCategory  string
	ErrorCode      string
	ExternalPostID string
	ExpiresAt      time.Time
	CreatedAt      time.Time
	CompletedAt    *time.Time
}

func (Attempt) TableName() string { return "publishing_attempts" }

type LibraryItem struct {
	ID              string
	TenantID        string
	ChannelID       *string
	Title           string
	Content         string
	LinkURL         string
	MediaKind       string
	Reel            bool
	PublishCount    int
	LastPublishedAt *time.Time
	ArchivedAt      *time.Time
	Version         int64
	CreatedBy       string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (LibraryItem) TableName() string { return "publishing_library_items" }

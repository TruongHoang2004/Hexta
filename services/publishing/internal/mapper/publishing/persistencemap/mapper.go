// Package persistencemap converts publishing rows to core values.
package persistencemap

import (
	"strings"

	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository/publishingmodel"
)

func Group(row publishingmodel.Group) types.PublishingGroup {
	return types.PublishingGroup{ID: row.ID, TenantID: row.TenantID, Name: row.Name, RequireApproval: row.RequireApproval, Version: row.Version,
		ChannelIDs: []string{}, Members: []types.PublishingGroupMember{}, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func Post(r publishingmodel.Post) types.Post {
	return types.Post{ID: r.ID, TenantID: r.TenantID, ChannelID: r.ChannelID, BatchID: text(r.BatchID), ClientRequestID: text(r.ClientRequestID),
		Content: r.Content, LinkURL: r.LinkURL, MediaKind: r.MediaKind, Reel: r.Reel, Status: r.Status, ScheduledAt: r.ScheduledAt, Version: r.Version, ContentRevision: r.ContentRevision,
		ApprovedRevision: r.ApprovedRevision, CreatedBy: r.CreatedBy, ScheduledBy: r.ScheduledBy, ReviewedBy: r.ReviewedBy, ReviewNote: r.ReviewNote,
		ReviewedAt: r.ReviewedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, AttemptID: text(r.AttemptID), ExternalPostID: r.ExternalPostID,
		ErrorCategory: r.ErrorCategory, ErrorCode: r.ErrorCode, RetryCount: r.RetryCount, RetryAt: r.RetryAt, LibraryItemID: text(r.LibraryItemID), ArchiveItem: r.ArchiveItem, BulkIndex: r.BulkIndex}
}

func PostRow(p types.Post) publishingmodel.Post {
	return publishingmodel.Post{ID: p.ID, TenantID: p.TenantID, ChannelID: p.ChannelID, BatchID: optional(p.BatchID), ClientRequestID: optional(p.ClientRequestID),
		Content: p.Content, LinkURL: p.LinkURL, MediaKind: p.MediaKind, Reel: p.Reel, Status: p.Status, ScheduledAt: p.ScheduledAt, Version: p.Version, ContentRevision: p.ContentRevision,
		ApprovedRevision: p.ApprovedRevision, CreatedBy: p.CreatedBy, ScheduledBy: p.ScheduledBy, ReviewedBy: p.ReviewedBy, ReviewNote: p.ReviewNote,
		ReviewedAt: p.ReviewedAt, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, AttemptID: optional(p.AttemptID), ExternalPostID: p.ExternalPostID,
		ErrorCategory: p.ErrorCategory, ErrorCode: p.ErrorCode, RetryCount: p.RetryCount, RetryAt: p.RetryAt, LibraryItemID: optional(p.LibraryItemID), ArchiveItem: p.ArchiveItem, BulkIndex: p.BulkIndex}
}

func ReviewRow(r types.PostReview) publishingmodel.Review {
	return publishingmodel.Review{ID: r.ID, TenantID: r.TenantID, PostID: r.PostID, ReviewerID: r.ReviewerID, Decision: r.Decision, Note: r.Note, Revision: r.Revision, CreatedAt: r.CreatedAt}
}

// GroupRow stores the group itself; the name key makes names unique per tenant regardless of case.
func GroupRow(value types.PublishingGroup) publishingmodel.Group {
	return publishingmodel.Group{ID: value.ID, TenantID: value.TenantID, Name: value.Name, NameKey: strings.ToLower(value.Name),
		RequireApproval: value.RequireApproval, Version: value.Version, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

func LibraryItem(r publishingmodel.LibraryItem) types.LibraryItem {
	return types.LibraryItem{ID: r.ID, TenantID: r.TenantID, ChannelID: text(r.ChannelID), Title: r.Title, Content: r.Content, LinkURL: r.LinkURL,
		MediaKind: r.MediaKind, Reel: r.Reel, PublishCount: r.PublishCount, LastPublishedAt: r.LastPublishedAt, ArchivedAt: r.ArchivedAt,
		Version: r.Version, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

func LibraryRow(v types.LibraryItem) publishingmodel.LibraryItem {
	return publishingmodel.LibraryItem{ID: v.ID, TenantID: v.TenantID, ChannelID: optional(v.ChannelID), Title: v.Title, Content: v.Content, LinkURL: v.LinkURL,
		MediaKind: v.MediaKind, Reel: v.Reel, PublishCount: v.PublishCount, LastPublishedAt: v.LastPublishedAt, ArchivedAt: v.ArchivedAt,
		Version: v.Version, CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
}

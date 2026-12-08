// Package persistencemap converts publishing rows to core values.
package persistencemap

import (
	"strings"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/publishingmodel"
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
		ErrorCategory: r.ErrorCategory, ErrorCode: r.ErrorCode, RetryCount: r.RetryCount, RetryAt: r.RetryAt}
}

func PostRow(p types.Post) publishingmodel.Post {
	return publishingmodel.Post{ID: p.ID, TenantID: p.TenantID, ChannelID: p.ChannelID, BatchID: optional(p.BatchID), ClientRequestID: optional(p.ClientRequestID),
		Content: p.Content, LinkURL: p.LinkURL, MediaKind: p.MediaKind, Reel: p.Reel, Status: p.Status, ScheduledAt: p.ScheduledAt, Version: p.Version, ContentRevision: p.ContentRevision,
		ApprovedRevision: p.ApprovedRevision, CreatedBy: p.CreatedBy, ScheduledBy: p.ScheduledBy, ReviewedBy: p.ReviewedBy, ReviewNote: p.ReviewNote,
		ReviewedAt: p.ReviewedAt, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, AttemptID: optional(p.AttemptID), ExternalPostID: p.ExternalPostID,
		ErrorCategory: p.ErrorCategory, ErrorCode: p.ErrorCode, RetryCount: p.RetryCount, RetryAt: p.RetryAt}
}

func ReviewRow(r types.PostReview) publishingmodel.Review {
	return publishingmodel.Review{ID: r.ID, TenantID: r.TenantID, PostID: r.PostID, ReviewerID: r.ReviewerID, Decision: r.Decision, Note: r.Note, Revision: r.Revision, CreatedAt: r.CreatedAt}
}

// GroupRow stores the group itself; the name key makes names unique per tenant regardless of case.
func GroupRow(value types.PublishingGroup) publishingmodel.Group {
	return publishingmodel.Group{ID: value.ID, TenantID: value.TenantID, Name: value.Name, NameKey: strings.ToLower(value.Name),
		RequireApproval: value.RequireApproval, Version: value.Version, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

// Package httpmap converts publishing use-case values to HTTP DTOs.
package httpmap

import (
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/present/http/dto"
)

func Group(value types.PublishingGroup) dto.PublishingGroup {
	result := dto.PublishingGroup{ID: value.ID, Name: value.Name, RequireApproval: value.RequireApproval, Version: value.Version,
		ChannelIDs: append([]string{}, value.ChannelIDs...), Members: make([]dto.PublishingGroupMember, len(value.Members))}
	for i, m := range value.Members {
		result.Members[i] = dto.PublishingGroupMember{UserID: m.UserID, Role: m.Role}
	}
	return result
}

func Groups(manageable bool, groups []types.PublishingGroup, channels []types.PublishingChannel) dto.PublishingGroupsResponse {
	result := dto.PublishingGroupsResponse{CanManage: manageable, Groups: make([]dto.PublishingGroup, len(groups)), Channels: make([]dto.PublishingChannel, len(channels))}
	for i, g := range groups {
		result.Groups[i] = Group(g)
	}
	for i, c := range channels {
		result.Channels[i] = dto.PublishingChannel{ID: c.ID, Platform: c.Platform, Name: c.Name}
	}
	return result
}

func Input(value dto.SavePublishingGroupRequest) types.PublishingGroupInput {
	members := make([]types.PublishingGroupMember, len(value.Members))
	for i, m := range value.Members {
		members[i] = types.PublishingGroupMember{UserID: m.UserID, Role: m.Role}
	}
	return types.PublishingGroupInput{Name: value.Name, RequireApproval: value.RequireApproval, ChannelIDs: value.ChannelIDs, Members: members, ExpectedVersion: value.ExpectedVersion}
}

func Post(p types.Post) dto.Post {
	return dto.Post{ID: p.ID, ChannelID: p.ChannelID, BatchID: p.BatchID, Content: p.Content, LinkURL: p.LinkURL, MediaIDs: p.MediaIDs, MediaKind: p.MediaKind, Reel: p.Reel, Status: p.Status, ScheduledAt: p.ScheduledAt,
		Version: p.Version, CreatedBy: p.CreatedBy, ReviewedBy: p.ReviewedBy, ReviewNote: p.ReviewNote, ReviewedAt: p.ReviewedAt, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		ExternalPostID: p.ExternalPostID, ErrorCategory: p.ErrorCategory, ErrorCode: p.ErrorCode, RetryAt: p.RetryAt}
}

func Posts(values []types.Post) dto.PostsResponse {
	result := dto.PostsResponse{Items: make([]dto.Post, len(values))}
	for i, p := range values {
		result.Items[i] = Post(p)
	}
	return result
}

func Access(values []types.ChannelAccess) dto.PublishingAccessResponse {
	result := dto.PublishingAccessResponse{Items: make([]dto.ChannelAccess, len(values))}
	for i, a := range values {
		result.Items[i] = dto.ChannelAccess{ChannelID: a.ID, Platform: a.Platform, Name: a.Name, Role: a.Role, RequireApproval: a.RequireApproval,
			CanCreate: a.CanCreate(), CanApprove: a.CanApprove(), CanPublishDirectly: a.CanPublishDirectly()}
	}
	return result
}

func PhotoUpload(v types.MediaUpload) dto.PhotoUpload {
	return dto.PhotoUpload{MediaID: v.MediaID, PutURL: v.PutURL, PutHeaders: v.PutHeaders, ExpiresAt: v.ExpiresAt}
}

func Photo(v types.PublishingPhoto) dto.Photo {
	return dto.Photo{MediaID: v.MediaID, Status: v.Status, URL: v.URL}
}

func Photos(values []types.PublishingPhoto) dto.PhotosResponse {
	result := dto.PhotosResponse{Items: make([]dto.Photo, len(values))}
	for i, v := range values {
		result.Items[i] = Photo(v)
	}
	return result
}

func LibraryItem(v types.LibraryItem) dto.LibraryItem {
	return dto.LibraryItem{ID: v.ID, ChannelID: v.ChannelID, Title: v.Title, Content: v.Content, LinkURL: v.LinkURL, MediaIDs: v.MediaIDs,
		MediaKind: v.MediaKind, Reel: v.Reel, PublishCount: v.PublishCount, LastPublishedAt: v.LastPublishedAt, ArchivedAt: v.ArchivedAt,
		Version: v.Version, UpdatedAt: v.UpdatedAt}
}

func LibraryItems(values []types.LibraryItem) dto.LibraryItemsResponse {
	result := dto.LibraryItemsResponse{Items: make([]dto.LibraryItem, len(values))}
	for i, v := range values {
		result.Items[i] = LibraryItem(v)
	}
	return result
}

func LibraryInput(v dto.SaveLibraryItemRequest) types.LibraryInput {
	return types.LibraryInput{ChannelID: v.ChannelID, Title: v.Title, Content: v.Content, LinkURL: v.LinkURL, MediaIDs: v.MediaIDs, Reel: v.Reel}
}

func Plan(v *dto.SchedulePlan) *types.SchedulePlan {
	if v == nil {
		return nil
	}
	return &types.SchedulePlan{StartDate: v.StartDate, Timezone: v.Timezone, TimeSlots: v.TimeSlots, Weekdays: v.Weekdays,
		MinGapMinutes: v.MinGapMinutes, AvoidConflicts: v.AvoidConflicts}
}

func Preview(times []types.PlannedTime, channels int) dto.BulkPreviewResponse {
	result := dto.BulkPreviewResponse{Items: make([]dto.PlannedTime, len(times)), TotalPosts: len(times) * channels}
	for i, p := range times {
		result.Items[i] = dto.PlannedTime{Index: i, ScheduledAt: p.At, Explicit: p.Explicit, Note: p.Note, Skipped: p.Skipped}
	}
	return result
}

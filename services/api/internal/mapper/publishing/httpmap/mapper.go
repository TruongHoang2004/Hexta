// Package httpmap converts publishing use-case values to HTTP DTOs.
package httpmap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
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

func Access(values []types.ChannelAccess) dto.PublishingAccessResponse {
	result := dto.PublishingAccessResponse{Items: make([]dto.ChannelAccess, len(values))}
	for i, a := range values {
		result.Items[i] = dto.ChannelAccess{ChannelID: a.ID, Platform: a.Platform, Name: a.Name, Role: a.Role, RequireApproval: a.RequireApproval,
			CanCreate: a.CanCreate(), CanApprove: a.CanApprove(), CanPublishDirectly: a.CanPublishDirectly()}
	}
	return result
}

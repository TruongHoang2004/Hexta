package dto

// PublishingGroupMember is one member's role on the group's channels.
type PublishingGroupMember struct {
	UserID string `json:"user_id" validate:"required,max=255"`
	Role   string `json:"role" validate:"required,oneof=manager approver editor viewer" enums:"manager,approver,editor,viewer"`
}

type PublishingGroup struct {
	ID              string                  `json:"id"`
	Name            string                  `json:"name"`
	RequireApproval bool                    `json:"require_approval"`
	Version         int64                   `json:"version"`
	ChannelIDs      []string                `json:"channel_ids"`
	Members         []PublishingGroupMember `json:"members"`
}

type PublishingChannel struct {
	ID       string `json:"id"`
	Platform string `json:"platform"`
	Name     string `json:"name"`
}

type PublishingGroupsResponse struct {
	// CanManage is false for members who are not an owner or admin, and while publishing is off.
	CanManage bool                `json:"can_manage"`
	Groups    []PublishingGroup   `json:"groups"`
	Channels  []PublishingChannel `json:"channels"`
}

type SavePublishingGroupRequest struct {
	Name            string                  `json:"name" validate:"required"`
	RequireApproval bool                    `json:"require_approval"`
	ChannelIDs      []string                `json:"channel_ids" validate:"max=200"`
	Members         []PublishingGroupMember `json:"members" validate:"max=200,dive"`
	// ExpectedVersion is required when updating.
	ExpectedVersion int64 `json:"expected_version"`
}

type PublishingGroupDeleteQuery struct {
	ExpectedVersion int64 `form:"expected_version" validate:"required,min=1"`
}

type ChannelAccess struct {
	ChannelID          string `json:"channel_id"`
	Platform           string `json:"platform"`
	Name               string `json:"name"`
	Role               string `json:"role" enums:"manager,approver,editor,viewer"`
	RequireApproval    bool   `json:"require_approval"`
	CanCreate          bool   `json:"can_create"`
	CanApprove         bool   `json:"can_approve"`
	CanPublishDirectly bool   `json:"can_publish_directly"`
}

type PublishingAccessResponse struct {
	Items []ChannelAccess `json:"items"`
}

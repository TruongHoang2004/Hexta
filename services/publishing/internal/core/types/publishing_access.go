package types

import "time"

// Publishing roles of a channel, from most to least able.
const (
	PublishingRoleManager  = "manager"
	PublishingRoleApprover = "approver"
	PublishingRoleEditor   = "editor"
	PublishingRoleViewer   = "viewer"
)

// publishingRoleRank orders roles; an unknown role ranks 0 and grants nothing.
var publishingRoleRank = map[string]int{PublishingRoleViewer: 1, PublishingRoleEditor: 2, PublishingRoleApprover: 3, PublishingRoleManager: 4}

// Publishing group limits.
const (
	PublishingGroupMaxName      = 80
	PublishingGroupMaxPerTenant = 50
	PublishingGroupMaxChannels  = 200
	PublishingGroupMaxMembers   = 200
)

// ValidPublishingRole reports whether role is one of the publishing roles.
func ValidPublishingRole(role string) bool { return publishingRoleRank[role] > 0 }

// PublishingGroup gives its members a role on its channels. Version is the optimistic version.
type PublishingGroup struct {
	ID, TenantID, Name   string
	RequireApproval      bool
	Version              int64
	ChannelIDs           []string
	Members              []PublishingGroupMember
	CreatedAt, UpdatedAt time.Time
}

type PublishingGroupMember struct {
	UserID, Role string
}

// PublishingGroupInput is a create or update of a whole group; ExpectedVersion is ignored on create.
type PublishingGroupInput struct {
	Name            string
	RequireApproval bool
	ChannelIDs      []string
	Members         []PublishingGroupMember
	ExpectedVersion int64
}

// PublishingChannel is a channel that can be posted to.
type PublishingChannel struct {
	ID, Platform, Name string
}

// ChannelAccess is what one member may do on one channel.
type ChannelAccess struct {
	PublishingChannel
	Role            string
	RequireApproval bool
}

func (a ChannelAccess) CanCreate() bool {
	return publishingRoleRank[a.Role] >= publishingRoleRank[PublishingRoleEditor]
}

func (a ChannelAccess) CanApprove() bool {
	return publishingRoleRank[a.Role] >= publishingRoleRank[PublishingRoleApprover]
}

// CanPublishDirectly: approvers and managers never wait for approval; editors wait where a group requires it.
func (a ChannelAccess) CanPublishDirectly() bool {
	return a.CanApprove() || (a.CanCreate() && !a.RequireApproval)
}

// ResolvePublishingAccess is the single rule for who may do what, used by every publishing use case. An administrator
// (tenant owner or admin) manages every channel. Anyone else gets the most able role among the groups holding both
// them and the channel; a channel they reach through no group is left out. A channel requires approval when any group
// holding it does, whether or not the member belongs to that group.
func ResolvePublishingAccess(admin bool, actor string, channels []PublishingChannel, groups []PublishingGroup) []ChannelAccess {
	roles, approval := map[string]string{}, map[string]bool{}
	for _, g := range groups {
		mine := ""
		for _, m := range g.Members {
			if m.UserID == actor {
				mine = m.Role
			}
		}
		for _, channel := range g.ChannelIDs {
			approval[channel] = approval[channel] || g.RequireApproval
			if publishingRoleRank[mine] > publishingRoleRank[roles[channel]] {
				roles[channel] = mine
			}
		}
	}
	result := []ChannelAccess{}
	for _, c := range channels {
		role := roles[c.ID]
		if admin {
			role = PublishingRoleManager
		}
		if role != "" {
			result = append(result, ChannelAccess{PublishingChannel: c, Role: role, RequireApproval: approval[c.ID]})
		}
	}
	return result
}

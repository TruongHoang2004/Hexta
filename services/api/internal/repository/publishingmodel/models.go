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

type GroupMember struct {
	TenantID string
	GroupID  string
	UserID   string
	Role     string
}

func (GroupMember) TableName() string { return "publishing_group_members" }

// Package quickreplymodel holds the GORM row of tenant quick replies.
package quickreplymodel

import "time"

type QuickReply struct {
	ID        string
	TenantID  string
	Title     string
	TitleKey  string
	Body      string
	Version   int64
	CreatedBy string
	UpdatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (QuickReply) TableName() string { return "quick_replies" }

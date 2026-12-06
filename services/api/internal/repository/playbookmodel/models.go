// Package playbookmodel holds the GORM rows of bot playbooks (tenant bot customization P1).
package playbookmodel

import "time"

type Playbook struct {
	TenantID        string
	BotID           string
	ActiveVersionID *string
	Version         int64
	UpdatedBy       string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

func (Playbook) TableName() string { return "bot_playbooks" }

type Version struct {
	ID          string
	TenantID    string
	BotID       string
	Number      int64
	Content     []byte `gorm:"type:jsonb"`
	ContentHash string
	CreatedBy   string
	UpdatedBy   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	PublishedAt *time.Time
	PublishedBy *string
}

func (Version) TableName() string { return "bot_playbook_versions" }

// Package aiinstructionsmodel holds the GORM row of the tenant's AI instructions.
package aiinstructionsmodel

import "time"

type Instructions struct {
	TenantID     string
	Instructions string
	Version      int64
	UpdatedBy    string
	UpdatedAt    time.Time
}

func (Instructions) TableName() string { return "tenant_ai_instructions" }

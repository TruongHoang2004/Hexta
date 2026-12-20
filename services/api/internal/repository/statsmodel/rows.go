// Package statsmodel holds the GORM scan rows of the tenant statistics rollup.
package statsmodel

import "time"

// TotalsRow is the sum of stats_hourly over an interval; ActiveCustomers comes from stats_active_customers.
type TotalsRow struct {
	InboundMessages     int64 `gorm:"column:inbound_messages"`
	OutboundMessages    int64 `gorm:"column:outbound_messages"`
	FailedMessages      int64 `gorm:"column:failed_messages"`
	NewConversations    int64 `gorm:"column:new_conversations"`
	ClosedConversations int64 `gorm:"column:closed_conversations"`
	Handoffs            int64 `gorm:"column:handoffs"`
	AISent              int64 `gorm:"column:ai_sent"`
	AIAutoSent          int64 `gorm:"column:ai_auto_sent"`
	AIDiscarded         int64 `gorm:"column:ai_discarded"`
	AIErrors            int64 `gorm:"column:ai_errors"`
	AIHeld              int64 `gorm:"column:ai_held"`
	FirstResponseMsSum  int64 `gorm:"column:first_response_ms_sum"`
	FirstResponseCount  int64 `gorm:"column:first_response_count"`
	AIInputTokens       int64 `gorm:"column:ai_input_tokens"`
	AIOutputTokens      int64 `gorm:"column:ai_output_tokens"`
	AICachedInputTokens int64 `gorm:"column:ai_cached_input_tokens"`
}

// PointRow is the totals of one time bucket.
type PointRow struct {
	Bucket time.Time `gorm:"column:bucket"`
	TotalsRow
}

// CustomerPointRow is the distinct active customers of one time bucket.
type CustomerPointRow struct {
	Bucket    time.Time `gorm:"column:bucket"`
	Customers int64     `gorm:"column:customers"`
}

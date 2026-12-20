// Package httpmap converts the tenant statistics result to its HTTP DTO.
package httpmap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
)

// Stats always emits a series array (never null) so clients can render an empty chart directly.
func Stats(value types.StatsResult) dto.StatsResponse {
	filters := dto.StatsFiltersResponse{From: value.Filter.From, To: value.Filter.To, Granularity: value.Filter.Granularity, Timezone: value.Filter.Timezone}
	if value.Filter.ConnectionID != "" {
		filters.ConnectionID = &value.Filter.ConnectionID
	}
	if value.Filter.BotID != "" {
		filters.BotID = &value.Filter.BotID
	}
	result := dto.StatsResponse{
		Filters: filters, Current: totals(value.Current), Previous: totals(value.Previous),
		Series:            make([]dto.StatsPointResponse, len(value.Series)),
		OpenConversations: value.OpenConversations, BotScoped: value.BotScoped, ComputedThrough: value.ComputedThrough,
	}
	for i, point := range value.Series {
		result.Series[i] = dto.StatsPointResponse{Bucket: point.Bucket, StatsTotalsResponse: totals(point.StatsTotals)}
	}
	return result
}

func totals(value types.StatsTotals) dto.StatsTotalsResponse {
	return dto.StatsTotalsResponse{
		InboundMessages: value.InboundMessages, OutboundMessages: value.OutboundMessages, FailedMessages: value.FailedMessages,
		NewConversations: value.NewConversations, ClosedConversations: value.ClosedConversations, ActiveCustomers: value.ActiveCustomers,
		Handoffs: value.Handoffs, AISent: value.AISent, AIAutoSent: value.AIAutoSent, AIDiscarded: value.AIDiscarded,
		AIErrors: value.AIErrors, AIHeld: value.AIHeld,
		FirstResponseAvgMs: value.FirstResponseAvgMs(), FirstResponseCount: value.FirstResponseCount,
		AIInputTokens: value.AIInputTokens, AIOutputTokens: value.AIOutputTokens, AICachedInputTokens: value.AICachedInputTokens,
	}
}

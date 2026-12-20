// Package persistencemap converts statistics scan rows to core types.
package persistencemap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/statsmodel"
)

// Totals converts one summed row; the caller adds ActiveCustomers, which is counted separately.
func Totals(row statsmodel.TotalsRow) types.StatsTotals {
	return types.StatsTotals{
		InboundMessages: row.InboundMessages, OutboundMessages: row.OutboundMessages, FailedMessages: row.FailedMessages,
		NewConversations: row.NewConversations, ClosedConversations: row.ClosedConversations,
		Handoffs: row.Handoffs, AISent: row.AISent, AIAutoSent: row.AIAutoSent, AIDiscarded: row.AIDiscarded,
		AIErrors: row.AIErrors, AIHeld: row.AIHeld,
		FirstResponseMsSum: row.FirstResponseMsSum, FirstResponseCount: row.FirstResponseCount,
		AIInputTokens: row.AIInputTokens, AIOutputTokens: row.AIOutputTokens, AICachedInputTokens: row.AICachedInputTokens,
	}
}

// Points converts bucket rows; customers maps a bucket start (Unix nanoseconds) to its distinct customers and is
// merged in so one point carries every figure of its bucket.
func Points(rows []statsmodel.PointRow, customers []statsmodel.CustomerPointRow) []types.StatsPoint {
	distinct := make(map[int64]int64, len(customers))
	for _, row := range customers {
		distinct[row.Bucket.UnixNano()] = row.Customers
	}
	points := make([]types.StatsPoint, len(rows))
	for i, row := range rows {
		totals := Totals(row.TotalsRow)
		totals.ActiveCustomers = distinct[row.Bucket.UnixNano()]
		points[i] = types.StatsPoint{Bucket: row.Bucket, StatsTotals: totals}
	}
	return points
}

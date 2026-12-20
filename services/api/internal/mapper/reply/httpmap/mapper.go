// Package httpmap converts reply proposals and AI answer readiness to HTTP DTOs.
package httpmap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
)

// Proposal maps a proposal; routing jobs and terminal non-candidates carry no text.
func Proposal(value types.ProposalView) dto.ReplyProposal {
	p := value.Proposal
	result := dto.ReplyProposal{
		ID: p.ID, TurnID: p.TurnID, Status: p.Status, Route: p.Route, Source: p.Source, ScriptVersionID: p.ScriptVersionID,
		ScriptName: value.ScriptName, ScriptVersion: value.ScriptVersion, AIRunID: p.AIRunID, Text: p.Text, Reason: p.Reason,
		Stale: value.Stale, RequestedBy: p.RequestedBy, DraftMessageID: p.DraftMessageID, CreatedAt: p.CreatedAt,
	}
	for _, citation := range value.Citations {
		result.Citations = append(result.Citations, dto.ProposalCitation{SourceID: citation.SourceID, Kind: citation.Kind, Label: citation.Label})
	}
	return result
}

func Proposals(values []types.ProposalView) []dto.ReplyProposal {
	result := make([]dto.ReplyProposal, len(values))
	for i, value := range values {
		result[i] = Proposal(value)
	}
	return result
}

// AIAnswerReadiness maps AI answer stats with the readiness bar and automatic answer limits.
func AIAnswerReadiness(stats types.AIAnswerStats) dto.AIAnswerReadiness {
	return dto.AIAnswerReadiness{Ready: stats.Ready(), Reviewed: stats.Reviewed, Accepted: stats.Accepted, AcceptRate: stats.AcceptRate(),
		MinReviewed: types.AutoAnswerMinReviewed, MinAcceptRate: types.AutoAnswerMinAcceptRate, WindowDays: int(types.AutoAnswerWindow.Hours() / 24),
		AutoSent24h: stats.AutoSent, DailyLimit: types.AutoAnswerDailyLimit, MinConfidence: types.AutoAnswerMinConfidence,
		MinRouteProbability: types.AutoAnswerMinRouteProbability}
}

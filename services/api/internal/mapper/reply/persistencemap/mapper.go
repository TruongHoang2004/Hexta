// Package persistencemap converts tenant reply settings and reply proposal rows to core values.
package persistencemap

import (
	"encoding/json"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/replymodel"
)

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// Settings maps a stored row; an unknown mode fails instead of being read as a send permission.
// Settings maps the settings row; Mode is not stored (P9c): the service derives it from the default inbox.
func Settings(row replymodel.Settings) (types.ReplySettings, error) {
	return types.ReplySettings{TenantID: row.TenantID, Configured: true, AutoSendAnswers: row.AutoSendAnswers, AutoSendWrittenAnswers: row.AutoSendWrittenAnswers, Version: row.Version, UpdatedBy: row.UpdatedBy, UpdatedAt: row.UpdatedAt}, nil
}

func SettingsRow(value types.ReplySettings) replymodel.Settings {
	return replymodel.Settings{TenantID: value.TenantID, AutoSendAnswers: value.AutoSendAnswers, AutoSendWrittenAnswers: value.AutoSendWrittenAnswers, Version: value.Version, UpdatedBy: value.UpdatedBy, UpdatedAt: value.UpdatedAt}
}

// citations decodes the stored cited source list. Citations only label a proposal for review (they grant
// nothing), so an unreadable value reads as no citations.
func citations(value string) []string {
	var ids []string
	if value == "" || json.Unmarshal([]byte(value), &ids) != nil || len(ids) == 0 {
		return nil
	}
	return ids
}

func citationsColumn(ids []string) string {
	if len(ids) == 0 {
		return "[]"
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func Proposal(row replymodel.Proposal) types.ReplyProposal {
	return types.ReplyProposal{
		ID: row.ID, TenantID: row.TenantID, ThreadID: row.ThreadID, TurnID: row.TurnID, TriggerMessageID: row.TriggerMessageID,
		ControlGeneration: row.ControlGeneration, ContextRevision: row.ContextRevision, Status: row.Status,
		Route: text(row.Route), Source: text(row.Source), ScriptVersionID: text(row.ScriptVersionID), AIRunID: text(row.AIRunID),
		Text: text(row.Text), Reason: text(row.Reason), RequestedBy: text(row.RequestedBy), DecidedBy: text(row.DecidedBy),
		SentMessageID: text(row.SentMessageID), Edited: row.Edited, CitedSourceIDs: citations(row.CitedSourceIDs), DraftMessageID: text(row.DraftMessageID), BotAgentID: text(row.BotAgentID), Version: row.Version,
		Usage:     types.TokenUsage{InputTokens: row.AIInputTokens, OutputTokens: row.AIOutputTokens, CachedInputTokens: row.AICachedInputTokens},
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

func ProposalRow(value types.ReplyProposal) replymodel.Proposal {
	return replymodel.Proposal{
		ID: value.ID, TenantID: value.TenantID, ThreadID: value.ThreadID, TurnID: value.TurnID, TriggerMessageID: value.TriggerMessageID,
		ControlGeneration: value.ControlGeneration, ContextRevision: value.ContextRevision, Status: value.Status,
		Route: optional(value.Route), Source: optional(value.Source), ScriptVersionID: optional(value.ScriptVersionID), AIRunID: optional(value.AIRunID),
		Text: optional(value.Text), Reason: optional(value.Reason), RequestedBy: optional(value.RequestedBy), DecidedBy: optional(value.DecidedBy),
		SentMessageID: optional(value.SentMessageID), Edited: value.Edited, CitedSourceIDs: citationsColumn(value.CitedSourceIDs), DraftMessageID: optional(value.DraftMessageID), BotAgentID: optional(value.BotAgentID), Version: value.Version,
		AIInputTokens: value.Usage.InputTokens, AIOutputTokens: value.Usage.OutputTokens, AICachedInputTokens: value.Usage.CachedInputTokens,
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt,
	}
}

// ProposalView maps a labelled row; staleness is a business derivation applied by the caller.
func ProposalView(row replymodel.ProposalLabel) types.ProposalView {
	view := types.ProposalView{Proposal: Proposal(row.Proposal), ScriptName: text(row.ScriptName)}
	if row.ScriptVersion != nil {
		view.ScriptVersion = *row.ScriptVersion
	}
	return view
}

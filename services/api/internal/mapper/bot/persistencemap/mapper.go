// Package persistencemap converts bot runtime rows to core values and back.
package persistencemap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/botmodel"
)

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func Decision(row botmodel.Decision) types.BotDecision {
	return types.BotDecision{ID: row.ID, TenantID: row.TenantID, EventID: row.EventID, TurnID: row.TurnID, ThreadID: row.ThreadID,
		TriggerMessageID: row.TriggerMessageID, BotAgentID: row.BotAgentID, RequestedBy: text(row.RequestedBy), Mode: row.Mode, Status: row.Status, Route: text(row.Route),
		ScriptVersionID: text(row.ScriptVersionID), Outcome: text(row.Outcome), Reason: text(row.Reason), TurnVersion: row.TurnVersion,
		ControlGeneration: row.ControlGeneration, ContextRevision: row.ContextRevision, Attempts: row.Attempts, AvailableAt: row.AvailableAt,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

func DecisionRow(value types.BotDecision) botmodel.Decision {
	return botmodel.Decision{ID: value.ID, TenantID: value.TenantID, EventID: value.EventID, TurnID: value.TurnID, ThreadID: value.ThreadID,
		TriggerMessageID: value.TriggerMessageID, BotAgentID: value.BotAgentID, RequestedBy: optional(value.RequestedBy), Mode: value.Mode, Status: value.Status, Route: optional(value.Route),
		ScriptVersionID: optional(value.ScriptVersionID), Outcome: optional(value.Outcome), Reason: optional(value.Reason), TurnVersion: value.TurnVersion,
		ControlGeneration: value.ControlGeneration, ContextRevision: value.ContextRevision, Attempts: value.Attempts, AvailableAt: value.AvailableAt,
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

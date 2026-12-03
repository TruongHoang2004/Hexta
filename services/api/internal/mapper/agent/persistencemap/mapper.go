// Package persistencemap converts agent foundation rows to core values.
package persistencemap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/agentmodel"
)

func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func Agent(row agentmodel.Agent) types.Agent {
	return types.Agent{ID: row.ID, TenantID: row.TenantID, Type: row.Type, MemberID: text(row.MemberID), BotID: text(row.BotID),
		Status: row.Status, ReviewPolicy: row.ReviewPolicy, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// Team maps a team with its member agent IDs; a team without agents has an empty, non-nil list.
func Team(row agentmodel.Team, agentIDs []string) types.Team {
	if agentIDs == nil {
		agentIDs = []string{}
	}
	return types.Team{ID: row.ID, TenantID: row.TenantID, Name: row.Name, Default: row.IsDefault, AgentIDs: agentIDs,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// Inbox maps an inbox with its connection IDs; an inbox without connections has an empty, non-nil list.
func Inbox(row agentmodel.Inbox, connectionIDs []string) types.Inbox {
	if connectionIDs == nil {
		connectionIDs = []string{}
	}
	return types.Inbox{ID: row.ID, TenantID: row.TenantID, Name: row.Name, Default: row.IsDefault, FirstAgentID: text(row.FirstAgentID),
		FallbackTeamID: row.FallbackTeamID, ConnectionIDs: connectionIDs, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

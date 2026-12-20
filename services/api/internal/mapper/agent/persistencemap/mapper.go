// Package persistencemap converts agent foundation rows to core values.
package persistencemap

import (
	"time"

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
	return types.Agent{ID: row.ID, TenantID: row.TenantID, Type: row.Type, MemberID: text(row.MemberID), BotID: text(row.BotID), Kind: row.Kind,
		Status: row.Status, ReviewPolicy: row.ReviewPolicy, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// Team maps a team with its members' agent IDs and user IDs; a team without members has empty, non-nil lists.
func Team(row agentmodel.Team, agentIDs, memberIDs []string) types.Team {
	if agentIDs == nil {
		agentIDs = []string{}
	}
	if memberIDs == nil {
		memberIDs = []string{}
	}
	return types.Team{ID: row.ID, TenantID: row.TenantID, Name: row.Name, Default: row.IsDefault, AgentIDs: agentIDs, MemberIDs: memberIDs,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// Inbox maps an inbox with its connection IDs; an inbox without connections has an empty, non-nil list.
func Inbox(row agentmodel.Inbox, connectionIDs []string) types.Inbox {
	if connectionIDs == nil {
		connectionIDs = []string{}
	}
	return types.Inbox{ID: row.ID, TenantID: row.TenantID, Name: row.Name, Default: row.IsDefault, FirstAgentID: text(row.FirstAgentID),
		FallbackTeamID: row.FallbackTeamID, InactivityMinutes: row.TurnInactivityMinutes, ConnectionIDs: connectionIDs, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// BotRow is a bot with its agent's state, as the bot list query reads it.
type BotRow struct {
	ID, TenantID, Name, Brain, Kind string
	TeamID                          *string
	IsDefault                       bool
	AgentID                         string
	Status, ReviewPolicy            string
	AutoSendAnswers                 bool
	AutoSendWrittenAnswers          bool
	CreatedAt, UpdatedAt            time.Time
}

// Bot maps a bot row with the inboxes whose first agent is its agent; a bot serving none has an empty, non-nil list.
func Bot(row BotRow, inboxIDs []string, stats types.AIAnswerStats) types.Bot {
	if inboxIDs == nil {
		inboxIDs = []string{}
	}
	return types.Bot{ID: row.ID, TenantID: row.TenantID, Name: row.Name, Brain: row.Brain, Kind: row.Kind, TeamID: text(row.TeamID), Default: row.IsDefault, AgentID: row.AgentID,
		Enabled: row.Status == types.AgentStatusActive, ReviewRequired: row.ReviewPolicy != types.ReviewPolicyNone, InboxIDs: inboxIDs,
		AutoSendAnswers: row.AutoSendAnswers, AutoSendWrittenAnswers: row.AutoSendWrittenAnswers, Stats: stats,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

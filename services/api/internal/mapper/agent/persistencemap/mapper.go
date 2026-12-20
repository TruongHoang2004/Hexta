// Package persistencemap converts agent model rows to core values.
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
	return types.Agent{ID: row.ID, TenantID: row.TenantID, Kind: row.Kind, BotID: text(row.BotID),
		Status: row.Status, ReviewPolicy: row.ReviewPolicy, Name: row.Name, TeamID: row.TeamID, InactivityMinutes: row.SessionInactivityMinutes,
		Default: row.IsDefault, ConnectionIDs: []string{}, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// Team maps a team with its members' user IDs; a team without members has an empty, non-nil list.
func Team(row agentmodel.Team, memberIDs []string) types.Team {
	if memberIDs == nil {
		memberIDs = []string{}
	}
	return types.Team{ID: row.ID, TenantID: row.TenantID, Name: row.Name, Default: row.IsDefault, MemberIDs: memberIDs,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

// BotRow is a bot with its agent's state, as the bot list query reads it.
type BotRow struct {
	ID, TenantID, Name     string
	IsDefault              bool
	AgentID                string
	Status, ReviewPolicy   string
	AutoSendAnswers        bool
	AutoSendWrittenAnswers bool
	CreatedAt, UpdatedAt   time.Time
}

// Bot maps a bot row with its agent's state and answer statistics.
func Bot(row BotRow, stats types.AIAnswerStats) types.Bot {
	return types.Bot{ID: row.ID, TenantID: row.TenantID, Name: row.Name, Default: row.IsDefault, AgentID: row.AgentID,
		Enabled: row.Status == types.AgentStatusActive, ReviewRequired: row.ReviewPolicy != types.ReviewPolicyNone,
		AutoSendAnswers: row.AutoSendAnswers, AutoSendWrittenAnswers: row.AutoSendWrittenAnswers, Stats: stats,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}

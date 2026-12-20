// Package httpmap converts agents, teams and inboxes to HTTP DTOs.
package httpmap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	replyhttp "github.com/TruongHoang2004/Hexta/services/api/internal/mapper/reply/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
)

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func ids(values []string) []string {
	return append(make([]string, 0, len(values)), values...)
}

func Agent(value types.Agent) dto.Agent {
	return dto.Agent{ID: value.ID, Type: value.Type, Kind: value.Kind, MemberID: optional(value.MemberID), BotID: optional(value.BotID), Status: value.Status,
		ReviewPolicy: value.ReviewPolicy, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

// Agents maps the list; an empty list is an empty JSON array, never null.
func Agents(values []types.Agent) dto.AgentsResponse {
	result := dto.AgentsResponse{Items: make([]dto.Agent, len(values))}
	for i, value := range values {
		result.Items[i] = Agent(value)
	}
	return result
}

func Team(value types.Team) dto.Team {
	return dto.Team{ID: value.ID, Name: value.Name, IsDefault: value.Default, MemberIDs: ids(value.MemberIDs), AgentIDs: ids(value.AgentIDs), CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

func Teams(values []types.Team) dto.TeamsResponse {
	result := dto.TeamsResponse{Items: make([]dto.Team, len(values))}
	for i, value := range values {
		result.Items[i] = Team(value)
	}
	return result
}

func Inbox(value types.Inbox) dto.Inbox {
	return dto.Inbox{ID: value.ID, Name: value.Name, IsDefault: value.Default, FirstAgentID: optional(value.FirstAgentID), FallbackTeamID: value.FallbackTeamID,
		TurnInactivityMinutes: value.InactivityMinutes, ConnectionIDs: ids(value.ConnectionIDs), CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

func Inboxes(values []types.Inbox) dto.InboxesResponse {
	result := dto.InboxesResponse{Items: make([]dto.Inbox, len(values))}
	for i, value := range values {
		result.Items[i] = Inbox(value)
	}
	return result
}

// InboxSettings maps an inbox with its routing rule.
func InboxSettings(value types.InboxSettings) dto.InboxSettingsResponse {
	return dto.InboxSettingsResponse{Inbox: Inbox(value.Inbox), BotEnabled: value.Routing.BotOn(), ReviewRequired: !value.Routing.AutoSend()}
}

func Bot(value types.Bot) dto.Bot {
	return dto.Bot{ID: value.ID, Name: value.Name, Brain: value.Brain, Kind: value.Kind, TeamID: optional(value.TeamID), IsDefault: value.Default, AgentID: value.AgentID, Enabled: value.Enabled,
		ReviewRequired: value.ReviewRequired, AutoSendAnswers: value.AutoSendAnswers, AutoSendWrittenAnswers: value.AutoSendWrittenAnswers,
		AIAnswers: replyhttp.AIAnswerReadiness(value.Stats), InboxIDs: ids(value.InboxIDs), CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

func Bots(values []types.Bot) dto.BotsResponse {
	result := dto.BotsResponse{Items: make([]dto.Bot, len(values))}
	for i, value := range values {
		result.Items[i] = Bot(value)
	}
	return result
}

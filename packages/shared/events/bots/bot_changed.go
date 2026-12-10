// Package bots holds bot registry events published by the bot runtime context.
package bots

import "errors"

// BotChangedTopic carries BotChanged inside events.Envelope. Producer: the bot registry (bot_outbox). Consumer: the
// conversation context, which keeps its bot Agent rows from it (the agents.bot_id foreign key no longer exists).
const BotChangedTopic = "hexta.bot.events.v1"

// BotChangedEventType is the envelope event_type and the outbox row type.
const BotChangedEventType = "bot.changed"

// Bot brain kinds.
const (
	BrainScript = "script"
	BrainAI     = "ai"
	BrainTeam   = "team"
)

// BotChanged is the full current state of one bot, emitted when it is created or changed. It is a snapshot, so a
// consumer applies it by upsert and a lost event heals with the next one; Version only grows per bot and a consumer
// ignores an event that is not newer than the one it stored. It carries no playbook, token or customer data.
type BotChanged struct {
	TenantID string `json:"tenant_id"`
	BotID    string `json:"bot_id"`
	// AgentID is the conversation agent of this bot (empty until the agent exists); a consumer that creates agents
	// reuses it so bot and agent ids stay paired.
	AgentID string `json:"agent_id,omitempty"`
	Name    string `json:"name"`
	// Brain is script, ai or team.
	Brain string `json:"brain"`
	// TeamID is the team of a team bot (brain team) and empty for every other bot.
	TeamID string `json:"team_id,omitempty"`
	// Enabled is whether the bot's agent takes conversations; ReviewRequired is whether its answers wait for staff.
	Enabled        bool  `json:"enabled"`
	ReviewRequired bool  `json:"review_required"`
	Version        int64 `json:"version"`
}

// Key orders events per bot.
func (e BotChanged) Key() string { return e.TenantID + ":" + e.BotID }

func (e BotChanged) Validate() error {
	if e.TenantID == "" || e.BotID == "" || e.Name == "" || e.Version < 1 {
		return errors.New("invalid bot change")
	}
	switch e.Brain {
	case BrainScript, BrainAI:
		if e.TeamID != "" {
			return errors.New("only a team bot has a team")
		}
	case BrainTeam:
		if e.TeamID == "" {
			return errors.New("a team bot needs a team")
		}
	default:
		return errors.New("unknown bot brain")
	}
	return nil
}

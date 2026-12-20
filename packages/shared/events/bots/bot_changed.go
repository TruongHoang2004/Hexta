// Package bots holds bot registry events published by the bot runtime context.
package bots

import "errors"

// BotChangedTopic carries BotChanged inside events.Envelope. Producer: the bot registry (bot_outbox). Consumer: the
// conversation context, which keeps its bot Agent rows from it (the agents.bot_id foreign key no longer exists).
const BotChangedTopic = "hexta.bot.events.v1"

// BotChangedEventType is the envelope event_type and the outbox row type.
const BotChangedEventType = "bot.changed"

// BrainAI is the only bot brain since EPIC-013 R3 (script and team bots are removed; R7 drops Brain and TeamID).
const BrainAI = "ai"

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
	// Brain is always ai.
	Brain string `json:"brain"`
	// TeamID is always empty (team bots are removed; the field goes in R7).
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
	if e.Brain != BrainAI {
		return errors.New("unknown bot brain")
	}
	if e.TeamID != "" {
		return errors.New("a bot has no team")
	}
	return nil
}

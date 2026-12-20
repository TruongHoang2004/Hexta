// Package bots holds bot registry events published by the bot runtime context.
package bots

import "errors"

// BotChangedTopic carries BotChanged inside events.Envelope. Producer: the bot registry (bot_outbox). Consumer: the
// conversation context, which keeps its bot Agent rows from it (the agents.bot_id foreign key no longer exists).
const BotChangedTopic = "hexta.bot.events.v1"

// BotChangedEventType is the envelope event_type and the outbox row type.
const BotChangedEventType = "bot.changed"

// BotChanged is the full current state of one AI bot (the only kind of bot, EPIC-013 D9), emitted when it is created
// or changed. It is a snapshot, so a consumer applies it by upsert and a lost event heals with the next one; Version
// only grows per bot and a consumer ignores an event that is not newer than the one it stored. It carries no playbook,
// token or customer data, and no team: a bot's fallback team belongs to its agent in the conversation context (E1),
// which this event never changes. Payloads written before EPIC-013 R4 also carried brain and team_id; consumers ignore
// those fields.
type BotChanged struct {
	TenantID string `json:"tenant_id"`
	BotID    string `json:"bot_id"`
	// AgentID is the conversation agent of this bot (empty until the agent exists); a consumer that creates agents
	// reuses it so bot and agent ids stay paired.
	AgentID string `json:"agent_id,omitempty"`
	Name    string `json:"name"`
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
	return nil
}

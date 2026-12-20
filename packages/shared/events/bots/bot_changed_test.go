package bots

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBotChangedValidation(t *testing.T) {
	base := BotChanged{TenantID: "t", BotID: "b", Name: "Bot", Brain: BrainAI, Enabled: true, Version: 1}
	for _, c := range []struct {
		name   string
		change func(*BotChanged)
		ok     bool
	}{
		{"ai bot", func(*BotChanged) {}, true},
		{"disabled bot is still a bot", func(e *BotChanged) { e.Enabled = false }, true},
		// EPIC-013 R3: script and team bots are removed; only an AI bot without a team is announced.
		{"script bot", func(e *BotChanged) { e.Brain = "script" }, false},
		{"team bot", func(e *BotChanged) { e.Brain, e.TeamID = "team", "team" }, false},
		{"team on an ai bot", func(e *BotChanged) { e.TeamID = "team" }, false},
		{"unknown brain", func(e *BotChanged) { e.Brain = "human" }, false},
		{"no tenant", func(e *BotChanged) { e.TenantID = "" }, false},
		{"no bot", func(e *BotChanged) { e.BotID = "" }, false},
		{"no name", func(e *BotChanged) { e.Name = "" }, false},
		{"version starts at 1", func(e *BotChanged) { e.Version = 0 }, false},
	} {
		e := base
		c.change(&e)
		if (e.Validate() == nil) != c.ok {
			t.Error(c.name, e.Validate())
		}
	}
}

func TestBotChangedKeyAndWireShape(t *testing.T) {
	e := BotChanged{TenantID: "t", BotID: "b", Name: "Bot", Brain: BrainAI, Version: 2}
	if e.Key() != "t:b" {
		t.Fatal(e.Key())
	}
	b, _ := json.Marshal(e)
	for _, forbidden := range []string{"token", "secret", "playbook", "prompt"} {
		if strings.Contains(strings.ToLower(string(b)), forbidden) {
			t.Fatalf("bot event must not carry %s: %s", forbidden, b)
		}
	}
}

package bots

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBotChangedValidation(t *testing.T) {
	base := BotChanged{TenantID: "t", BotID: "b", Name: "Bot", Enabled: true, Version: 1}
	for _, c := range []struct {
		name   string
		change func(*BotChanged)
		ok     bool
	}{
		{"ai bot", func(*BotChanged) {}, true},
		{"disabled bot is still a bot", func(e *BotChanged) { e.Enabled = false }, true},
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
	e := BotChanged{TenantID: "t", BotID: "b", Name: "Bot", Version: 2}
	if e.Key() != "t:b" {
		t.Fatal(e.Key())
	}
	b, _ := json.Marshal(e)
	// EPIC-013 R4: the event carries neither a brain (every bot is an AI bot) nor a team (the agent owns it).
	for _, forbidden := range []string{"token", "secret", "playbook", "prompt", "brain", "team_id"} {
		if strings.Contains(strings.ToLower(string(b)), forbidden) {
			t.Fatalf("bot event must not carry %s: %s", forbidden, b)
		}
	}
}

// A payload written before EPIC-013 R4 still decodes: its brain and team_id are ignored.
func TestBotChangedIgnoresRetiredFields(t *testing.T) {
	var e BotChanged
	if err := json.Unmarshal([]byte(`{"tenant_id":"t","bot_id":"b","name":"Bot","brain":"ai","team_id":"team","enabled":true,"version":3}`), &e); err != nil {
		t.Fatal(err)
	}
	if err := e.Validate(); err != nil || e.Name != "Bot" || !e.Enabled || e.Version != 3 {
		t.Fatalf("old payload = %+v, %v", e, err)
	}
}

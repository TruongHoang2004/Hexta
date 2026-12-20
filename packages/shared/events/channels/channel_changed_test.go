package channels

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChannelChangedValidation(t *testing.T) {
	base := ChannelChanged{TenantID: "t", ChannelID: "c", Platform: "facebook", AccountID: "page", Active: true, Version: 1}
	for _, c := range []struct {
		name   string
		change func(*ChannelChanged)
		ok     bool
	}{
		{"connected", func(*ChannelChanged) {}, true},
		{"disconnected keeps the row", func(e *ChannelChanged) { e.Active, e.Version = false, 2 }, true},
		{"no tenant", func(e *ChannelChanged) { e.TenantID = "" }, false},
		{"no channel", func(e *ChannelChanged) { e.ChannelID = "" }, false},
		{"no platform", func(e *ChannelChanged) { e.Platform = "" }, false},
		{"no account", func(e *ChannelChanged) { e.AccountID = "" }, false},
		{"version must start at 1", func(e *ChannelChanged) { e.Version = 0 }, false},
	} {
		e := base
		c.change(&e)
		if (e.Validate() == nil) != c.ok {
			t.Error(c.name, e.Validate())
		}
	}
}

// The payload is a snapshot keyed per channel and never carries credentials.
func TestChannelChangedKeyAndWireShape(t *testing.T) {
	e := ChannelChanged{TenantID: "t", ChannelID: "c", Platform: "facebook", AccountID: "page", Version: 3}
	if e.Key() != "t:c" {
		t.Fatal(e.Key())
	}
	b, _ := json.Marshal(e)
	for _, forbidden := range []string{"token", "secret", "credential"} {
		if strings.Contains(strings.ToLower(string(b)), forbidden) {
			t.Fatalf("channel event must not carry %s: %s", forbidden, b)
		}
	}
}

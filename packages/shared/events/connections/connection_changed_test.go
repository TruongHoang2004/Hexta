package connections

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestConnectionChangedValidation(t *testing.T) {
	base := ConnectionChanged{TenantID: "t", ConnectionID: "c", Platform: "facebook", AccountID: "page", Enabled: true, Status: StatusActive, Version: 1}
	for _, c := range []struct {
		name   string
		change func(*ConnectionChanged)
		ok     bool
	}{
		{"active", func(*ConnectionChanged) {}, true},
		{"paused", func(e *ConnectionChanged) { e.Status, e.Enabled = StatusPaused, false }, true},
		{"auth expired with error", func(e *ConnectionChanged) { e.Status, e.LastErrorCode = StatusAuthExpired, "token" }, true},
		{"disconnected", func(e *ConnectionChanged) { e.Status = StatusDisconnected }, true},
		{"unknown status", func(e *ConnectionChanged) { e.Status = "deleted" }, false},
		{"no tenant", func(e *ConnectionChanged) { e.TenantID = "" }, false},
		{"no connection", func(e *ConnectionChanged) { e.ConnectionID = "" }, false},
		{"no platform", func(e *ConnectionChanged) { e.Platform = "" }, false},
		{"no account", func(e *ConnectionChanged) { e.AccountID = "" }, false},
		{"version starts at 1", func(e *ConnectionChanged) { e.Version = 0 }, false},
	} {
		e := base
		c.change(&e)
		if (e.Validate() == nil) != c.ok {
			t.Error(c.name, e.Validate())
		}
	}
}

func TestConnectionChangedKeyAndWireShapeCarryNoCredentials(t *testing.T) {
	e := ConnectionChanged{TenantID: "t", ConnectionID: "c", Platform: "telegram", AccountID: "bot", Status: StatusActive, Version: 2}
	if e.Key() != "t:c" {
		t.Fatal(e.Key())
	}
	b, _ := json.Marshal(e)
	for _, forbidden := range []string{"token", "secret", "credential", "ciphertext"} {
		if strings.Contains(strings.ToLower(string(b)), forbidden) {
			t.Fatalf("connection event must not carry %s: %s", forbidden, b)
		}
	}
}

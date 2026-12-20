package httpmap

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

// Empty links are JSON null or [] as documented, never empty strings.
func TestAgentDTOsKeepAbsentLinksNull(t *testing.T) {
	body, err := json.Marshal(struct {
		A any
		T any
		L any
	}{Agent(types.Agent{ID: "a", Kind: types.AgentKindBot, BotID: "b"}), Agent(types.Agent{ID: "t", Kind: types.AgentKindTeam}), Agents(nil)})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"bot_id":"b"`, `"bot_id":null`, `"connection_ids":[]`, `"items":[]`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("missing %s in %s", want, body)
		}
	}
	// EPIC-013 R4: an agent is a bot or a team; it has no type and no member.
	for _, gone := range []string{`"type"`, `"member_id"`} {
		if strings.Contains(string(body), gone) {
			t.Errorf("unexpected %s in %s", gone, body)
		}
	}
}

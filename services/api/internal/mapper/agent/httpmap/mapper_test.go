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
		I any
		L any
	}{Agent(types.Agent{ID: "a", Type: types.AgentTypeBot, BotID: "b"}), Inbox(types.Inbox{ID: "i"}), Agents(nil)})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"member_id":null`, `"bot_id":"b"`, `"first_agent_id":null`, `"connection_ids":[]`, `"items":[]`} {
		if !strings.Contains(string(body), want) {
			t.Errorf("missing %s in %s", want, body)
		}
	}
}

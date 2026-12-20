package types

import (
	"testing"
	"time"
)

// An agent's routing rule (EPIC-013 R4, design section 4.2): only an enabled bot agent puts a bot on a conversation,
// and only a bot agent without review sends its eligible replies itself. A team agent and a disabled bot agent leave
// every new conversation waiting for the team.
func TestAgentRoutingRule(t *testing.T) {
	cases := []struct {
		name                    string
		routing                 AgentRouting
		botOn, botAgent, autoOn bool
	}{
		{"team agent", AgentRouting{AgentID: "a", AgentKind: AgentKindTeam, TeamID: "team"}, false, false, false},
		{"disabled bot agent", AgentRouting{AgentID: "a", AgentKind: AgentKindBot, TeamID: "team"}, false, true, false},
		{"bot agent with review", AgentRouting{AgentID: "a", AgentKind: AgentKindBot, BotAgentID: "a", ReviewPolicy: ReviewPolicyRequired}, true, true, false},
		{"bot agent without review", AgentRouting{AgentID: "a", AgentKind: AgentKindBot, BotAgentID: "a", ReviewPolicy: ReviewPolicyNone}, true, true, true},
		{"unknown review policy keeps review", AgentRouting{AgentID: "a", AgentKind: AgentKindBot, BotAgentID: "a", ReviewPolicy: "sometimes"}, true, true, false},
		{"no agent fails closed", AgentRouting{}, false, false, false},
	}
	for _, tc := range cases {
		if tc.routing.BotOn() != tc.botOn || tc.routing.BotAgent() != tc.botAgent || tc.routing.AutoSend() != tc.autoOn {
			t.Errorf("%s: bot on %v, bot agent %v, auto send %v", tc.name, tc.routing.BotOn(), tc.routing.BotAgent(), tc.routing.AutoSend())
		}
	}
}

// E5: the inactivity window is the agent's, in minutes; zero (unknown) is the 24 h default.
func TestInactivityWindowPerAgent(t *testing.T) {
	for minutes, want := range map[int]time.Duration{0: TurnInactivityWindow, -5: TurnInactivityWindow, 60: time.Hour, InactivityMax: 7 * 24 * time.Hour} {
		if got := InactivityWindow(minutes); got != want {
			t.Errorf("%d minutes: got %s, want %s", minutes, got, want)
		}
	}
}

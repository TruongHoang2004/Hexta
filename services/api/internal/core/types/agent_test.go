package types

import "testing"

func TestBotAgentStateFor(t *testing.T) {
	cases := map[string]BotAgentState{
		ReplyModeOff:      {Status: AgentStatusDisabled, ReviewPolicy: ReviewPolicyRequired},
		"":                {Status: AgentStatusDisabled, ReviewPolicy: ReviewPolicyRequired},
		"unknown":         {Status: AgentStatusDisabled, ReviewPolicy: ReviewPolicyRequired},
		ReplyModeSuggest:  {Status: AgentStatusActive, ReviewPolicy: ReviewPolicyRequired, FirstOnInbox: true},
		ReplyModeAutoSend: {Status: AgentStatusActive, ReviewPolicy: ReviewPolicyNone, FirstOnInbox: true},
	}
	for mode, want := range cases {
		if got := BotAgentStateFor(mode); got != want {
			t.Errorf("BotAgentStateFor(%q) = %+v, want %+v", mode, got, want)
		}
	}
}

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

func TestTurnAssignmentFor(t *testing.T) {
	sale, handler := "sale", "handler"
	open := func(control string, assignee *string, needsHuman bool) MessagingTurn {
		return MessagingTurn{Lifecycle: TurnOpen, Control: control, AssigneeID: assignee, NeedsHuman: needsHuman, LastHandlerID: &handler}
	}
	closed := func(assignee, last *string) MessagingTurn {
		return MessagingTurn{Lifecycle: TurnClosed, Control: "sales", AssigneeID: assignee, LastHandlerID: last}
	}
	cases := []struct {
		name  string
		turn  MessagingTurn
		bot   bool
		agent *string
		team  bool
	}{
		{"bot active", open("system", nil, false), true, nil, false},
		{"waiting for staff", open("sales", nil, true), false, nil, true},
		{"unassigned without escalation", open("sales", nil, false), false, nil, true},
		{"staff active", open("sales", &sale, false), false, &sale, true},
		{"staff active with escalation", open("sales", &sale, true), false, &sale, true},
		{"unknown: system with escalation", open("system", nil, true), false, nil, true},
		{"unknown: system with assignee", open("system", &sale, false), false, nil, true},
		{"closed with assignee", closed(&sale, &sale), false, &sale, false},
		{"closed after return to bot", closed(nil, &handler), false, &handler, false},
		{"closed never handled", closed(nil, nil), false, nil, false},
	}
	for _, tc := range cases {
		got := TurnAssignmentFor(tc.turn)
		if got.BotAgent != tc.bot || got.SalesTeam != tc.team || (got.MemberID == nil) != (tc.agent == nil) || (got.MemberID != nil && *got.MemberID != *tc.agent) {
			t.Errorf("%s: got %+v", tc.name, got)
		}
	}
}

func TestBotKinds(t *testing.T) {
	for kind, worker := range map[string]bool{BotKindAI: true, BotKindScript: true, BotKindPerson: false, "webhook": false, "": false} {
		if WorkerBotKind(kind) != worker {
			t.Errorf("%q: worker %v", kind, !worker)
		}
	}
}

package dto

import "time"

// BotTestTurnDTO is one earlier message of a sample conversation; role is customer or shop.
type BotTestTurnDTO struct {
	Role string `json:"role" enums:"customer,shop"`
	Text string `json:"text"`
}

// BotTestExpectDTO is what a test case expects; empty fields are not checked. route is script, answer, clarify or
// handoff; intent is purchase, after_sales or information; rule_id names a playbook rule that must apply.
type BotTestExpectDTO struct {
	Route          string   `json:"route"`
	Intent         string   `json:"intent"`
	MustContain    []string `json:"must_contain"`
	MustNotContain []string `json:"must_not_contain"`
	RuleID         string   `json:"rule_id"`
}

// BotTestCaseContentDTO is a test case's sample conversation (at most 20 earlier messages), the customer's latest
// message and the expectation.
type BotTestCaseContentDTO struct {
	Conversation []BotTestTurnDTO `json:"conversation"`
	Message      string           `json:"message"`
	Expect       BotTestExpectDTO `json:"expect"`
}

// BotTestCaseResponse is a stored test case.
type BotTestCaseResponse struct {
	ID        string                `json:"id"`
	Name      string                `json:"name"`
	Content   BotTestCaseContentDTO `json:"content"`
	Version   int64                 `json:"version"`
	UpdatedAt time.Time             `json:"updated_at"`
}

// BotTestCaseListResponse lists a bot's test cases (at most 10).
type BotTestCaseListResponse struct {
	Items []BotTestCaseResponse `json:"items"`
}

// SaveBotTestCaseRequest creates or replaces a test case; expected_version is the case's version last read (omit or 0
// when creating).
type SaveBotTestCaseRequest struct {
	Name            string                 `json:"name" validate:"required,max=200"`
	Content         *BotTestCaseContentDTO `json:"content" validate:"required"`
	ExpectedVersion int64                  `json:"expected_version" validate:"min=0"`
}

// PlaygroundRequest asks what the bot would answer: which is draft (default; the published version when there is no
// draft) or active.
type PlaygroundRequest struct {
	Which        string           `json:"which" validate:"omitempty,oneof=draft active"`
	Conversation []BotTestTurnDTO `json:"conversation" validate:"omitempty,max=20"`
	Message      string           `json:"message" validate:"required,max=4000"`
}

// PlaygroundResultResponse is what the bot would do; nothing was sent. rules lists the playbook rule IDs that shaped
// the decision.
type PlaygroundResultResponse struct {
	ContentHash     string   `json:"content_hash"`
	Route           string   `json:"route" enums:"script,answer,clarify,handoff"`
	Text            string   `json:"text"`
	Reason          string   `json:"reason"`
	HandoffReason   string   `json:"handoff_reason,omitempty"`
	CustomerIntent  string   `json:"customer_intent,omitempty" enums:"purchase,after_sales,information"`
	RequiresReview  bool     `json:"requires_review"`
	ScriptVersionID string   `json:"script_version_id,omitempty"`
	CitedSourceIDs  []string `json:"cited_source_ids"`
	Rules           []string `json:"rules"`
	Simulated       bool     `json:"simulated"`
}

// RunBotTestsRequest chooses the version to test: draft (default) or active.
type RunBotTestsRequest struct {
	Which string `json:"which" validate:"omitempty,oneof=draft active"`
}

// BotTestCaseResultResponse is one test case's outcome; failures says what did not match.
type BotTestCaseResultResponse struct {
	CaseID   string                   `json:"case_id"`
	Name     string                   `json:"name"`
	Passed   bool                     `json:"passed"`
	Failures []BotTestFailureResponse `json:"failures"`
	Result   PlaygroundResultResponse `json:"result"`
}

// BotTestRunResponse is a run of the bot's test cases. passed is true when every case passed; recorded is true when
// the tested content hash was stored (it then allows automatic AI answers for that content).
type BotTestRunResponse struct {
	Which       string                      `json:"which"`
	ContentHash string                      `json:"content_hash"`
	Passed      bool                        `json:"passed"`
	Recorded    bool                        `json:"recorded"`
	Results     []BotTestCaseResultResponse `json:"results"`
}

// BotTestFailureResponse is one expectation a test case did not meet. code: route and intent (expected and actual
// values; actual is empty when the result has none), rule (expected is the rule ID that did not apply),
// missing_phrase or forbidden_phrase (expected is the phrase); rate_limited or run_error when the case could not run.
type BotTestFailureResponse struct {
	Code     string `json:"code" enums:"route,intent,rule,missing_phrase,forbidden_phrase,rate_limited,run_error"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
}

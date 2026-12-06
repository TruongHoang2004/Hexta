package types

import (
	"fmt"
	"strings"
	"time"
)

// Bot test cases and the playbook playground (tenant bot customization P3, owner decision B7). A test case is a sample
// conversation plus what the shop expects the bot to do; running it never sends anything to a customer.

// Test case limits (characters after trimming, unless stated).
const (
	BotTestCasesMax        = 10
	BotTestNameRunes       = 80
	BotTestTurnsMax        = 20
	BotTestTurnRunes       = 1000
	BotTestMessageRunes    = 1000
	BotTestPhrasesMax      = 5
	BotTestPhraseRunes     = 100
	PlaygroundWhichDraft   = "draft"
	PlaygroundWhichActive  = "active"
	TestTurnCustomer       = "customer"
	TestTurnShop           = "shop"
	BotTestRouteScript     = "script"
	BotTestRouteAnswer     = "answer"
	BotTestRouteClarify    = "clarify"
	BotTestRouteHandoff    = "handoff"
	botTestRuleIDMaxLength = 32
)

// BotTestRoutes are the routes a test case may expect (the same names as a reply candidate's route).
var BotTestRoutes = []string{BotTestRouteScript, BotTestRouteAnswer, BotTestRouteClarify, BotTestRouteHandoff}

// BotTestTurn is one earlier message of a sample conversation.
type BotTestTurn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// BotTestExpect is what a test case expects; every set field must hold. Empty fields are not checked.
type BotTestExpect struct {
	Route          string   `json:"route"`
	Intent         string   `json:"intent"`
	MustContain    []string `json:"must_contain"`
	MustNotContain []string `json:"must_not_contain"`
	RuleID         string   `json:"rule_id"`
}

// BotTestCaseContent is a test case's content: earlier messages, the customer's latest message and the expectation.
type BotTestCaseContent struct {
	Conversation []BotTestTurn `json:"conversation"`
	Message      string        `json:"message"`
	Expect       BotTestExpect `json:"expect"`
}

// BotTestCase is a stored test case.
type BotTestCase struct {
	ID, TenantID, BotID, Name string
	Content                   BotTestCaseContent
	Version                   int64
	CreatedBy                 string
	CreatedAt, UpdatedAt      time.Time
}

// Normalize trims texts, drops empty items and returns the first problem.
func (c BotTestCaseContent) Normalize() (BotTestCaseContent, *PlaybookProblem) {
	var problem *PlaybookProblem
	text := func(field, value string, max int) string {
		value = strings.TrimSpace(value)
		if problem == nil {
			problem = playbookText(field, value, max)
		}
		return value
	}
	out := BotTestCaseContent{Conversation: []BotTestTurn{}}
	for _, turn := range c.Conversation {
		role := strings.TrimSpace(turn.Role)
		body := text("conversation.text", turn.Text, BotTestTurnRunes)
		if role != TestTurnCustomer && role != TestTurnShop && problem == nil {
			problem = &PlaybookProblem{"conversation.role", "must be customer or shop"}
		}
		if body != "" {
			out.Conversation = append(out.Conversation, BotTestTurn{Role: role, Text: body})
		}
	}
	if len(out.Conversation) > BotTestTurnsMax && problem == nil {
		problem = &PlaybookProblem{"conversation", fmt.Sprintf("must have at most %d messages", BotTestTurnsMax)}
	}
	out.Message = text("message", c.Message, BotTestMessageRunes)
	if out.Message == "" && problem == nil {
		problem = &PlaybookProblem{"message", "is required"}
	}
	phrases := func(field string, values []string) []string {
		result := []string{}
		for _, value := range values {
			if value = text(field, value, BotTestPhraseRunes); value != "" {
				result = append(result, value)
			}
		}
		if len(result) > BotTestPhrasesMax && problem == nil {
			problem = &PlaybookProblem{field, fmt.Sprintf("must have at most %d phrases", BotTestPhrasesMax)}
		}
		return result
	}
	e := c.Expect
	out.Expect = BotTestExpect{Route: strings.TrimSpace(e.Route), Intent: strings.TrimSpace(e.Intent), RuleID: text("expect.rule_id", e.RuleID, botTestRuleIDMaxLength),
		MustContain: phrases("expect.must_contain", e.MustContain), MustNotContain: phrases("expect.must_not_contain", e.MustNotContain)}
	if out.Expect.Route != "" && !contains(BotTestRoutes, out.Expect.Route) && problem == nil {
		problem = &PlaybookProblem{"expect.route", "must be one of " + strings.Join(BotTestRoutes, ", ")}
	}
	if out.Expect.Intent != "" && ValidCustomerIntent(out.Expect.Intent) == "" && problem == nil {
		problem = &PlaybookProblem{"expect.intent", "must be purchase, after_sales or information"}
	}
	e = out.Expect
	if e.Route == "" && e.Intent == "" && e.RuleID == "" && len(e.MustContain) == 0 && len(e.MustNotContain) == 0 && problem == nil {
		problem = &PlaybookProblem{"expect", "needs at least one expectation"}
	}
	return out, problem
}

// NormalizeBotTestName trims and checks a test case name.
func NormalizeBotTestName(name string) (string, *PlaybookProblem) {
	name = strings.TrimSpace(name)
	if name == "" {
		return name, &PlaybookProblem{"name", "is required"}
	}
	return name, playbookText("name", name, BotTestNameRunes)
}

// PlaygroundInput is one playground run: which version of the playbook, the earlier messages and the latest one.
type PlaygroundInput struct {
	Which        string
	Conversation []BotTestTurn
	Message      string
}

// PlaygroundResult is what the bot would do for the input; nothing was sent.
type PlaygroundResult struct {
	// ContentHash identifies the playbook content that was run.
	ContentHash string
	Route       string
	Text        string
	Reason      string
	// HandoffReason is set for a handoff.
	HandoffReason  string
	CustomerIntent string
	RequiresReview bool
	// ScriptVersionID is the script version a script answer would send.
	ScriptVersionID string
	CitedSourceIDs  []string
	// Rules lists the playbook rules that shaped the decision, in order.
	Rules []string
	// Simulated is true when the AI service used offline fakes.
	Simulated bool
}

// BotTestCaseResult is one test case's outcome.
type BotTestCaseResult struct {
	CaseID, Name string
	Passed       bool
	// Failures says what did not match, with the expected and actual values (the web words them).
	Failures []BotTestFailure
	Result   PlaygroundResult
}

// Test failure codes: route and intent compare values, rule names the rule ID that did not apply, missing_phrase and
// forbidden_phrase name the phrase.
const (
	BotTestFailureRoute           = "route"
	BotTestFailureIntent          = "intent"
	BotTestFailureRule            = "rule"
	BotTestFailureMissingPhrase   = "missing_phrase"
	BotTestFailureForbiddenPhrase = "forbidden_phrase"
	// The case could not run: the playground limit was reached, or another error.
	BotTestFailureRateLimited = "rate_limited"
	BotTestFailureRunError    = "run_error"
)

// BotTestFailure is one expectation a test case's result did not meet. Actual is empty when the result has no value
// (for example no customer intent).
type BotTestFailure struct {
	Code, Expected, Actual string
}

// BotTestRun is a run of the bot's test cases against one version of its playbook.
type BotTestRun struct {
	Which       string
	ContentHash string
	Results     []BotTestCaseResult
	// Passed is true when there is at least one case and every case passed.
	Passed bool
	// Recorded is true when this run's content hash is now the bot's tested hash (a passed run).
	Recorded bool
}

// BotConfigureGrant lets a member edit bot playbooks, use the playground and manage test cases (owner decision B4).
type BotConfigureGrant struct {
	UserID, GrantedBy string
	CreatedAt         time.Time
}

// BotConfigureAccess is what the caller may do with bot playbooks: the owner always may; a member with a grant may.
type BotConfigureAccess struct {
	CanConfigure, Owner bool
}

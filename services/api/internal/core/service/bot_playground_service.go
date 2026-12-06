package service

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// AIPreviewer asks the AI service for one candidate without a durable run (AI service /internal/v1/preview).
type AIPreviewer interface {
	Preview(context.Context, types.AIRunRequest) (types.AIRun, error)
}

// Playground limits: every AI call costs money, so a workspace gets a bounded number of previews per window (kept in
// this process; several API instances each allow their own window).
const (
	playgroundWindow      = 10 * time.Minute
	playgroundWindowCalls = 40
	playgroundWorkers     = 3
	playgroundRunTimeout  = 150 * time.Second
)

// BotPlaygroundService runs a bot's playbook on sample conversations without sending anything (tenant bot
// customization P3, owner decision B7): a playground for one message and the shop's own test cases. Only the tenant
// owner uses it; every member reads the test cases. A run uses the same decision core as the bot worker (planReply),
// with the AI service's preview instead of a durable run, so live tools (stock, orders) are not available.
type BotPlaygroundService struct {
	store        repository.BotPlaybookStore
	scripts      ReplyScriptSource
	instructions AIInstructionsSource
	ai           AIPreviewer
	now          func() time.Time

	mu    sync.Mutex
	calls map[string][]time.Time
}

// NewBotPlaygroundService wires the playground to the workspace's scripts and AI instructions (the same reads the
// bot worker uses) and the AI service's preview.
func NewBotPlaygroundService(store repository.BotPlaybookStore, scripts *ScriptService, instructions *AIInstructionsService, ai AIPreviewer) *BotPlaygroundService {
	return newBotPlaygroundService(store, scripts, instructions, ai)
}

func newBotPlaygroundService(store repository.BotPlaybookStore, scripts ReplyScriptSource, instructions AIInstructionsSource, ai AIPreviewer) *BotPlaygroundService {
	return &BotPlaygroundService{store: store, scripts: scripts, instructions: instructions, ai: ai, now: func() time.Time { return time.Now().UTC() },
		calls: map[string][]time.Time{}}
}

// allow counts one AI call against the workspace's window.
func (s *BotPlaygroundService) allow(tenant string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	recent := s.calls[tenant][:0:0]
	for _, at := range s.calls[tenant] {
		if now.Sub(at) < playgroundWindow {
			recent = append(recent, at)
		}
	}
	if len(recent) >= playgroundWindowCalls {
		s.calls[tenant] = recent
		return false
	}
	s.calls[tenant] = append(recent, now)
	return true
}

// access checks an active member (the owner when owner is true) of the tenant and an AI bot of it.
func (s *BotPlaygroundService) access(ctx context.Context, r repository.BotPlaybookStore, tenant, actor, bot string, owner bool) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	if _, err := uuid.Parse(bot); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid bot ID required")
	}
	scope, err := r.Scope(ctx, tenant, actor)
	if err != nil {
		return err
	}
	if !scope.Active || !scope.Member {
		return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
	}
	if owner {
		allowed, err := mayConfigure(ctx, r, tenant, actor, scope)
		if err != nil {
			return err
		}
		if !allowed {
			return apperrors.ErrForbidden(ctx).SetDetail("only the tenant owner or a member allowed to configure bots can use the playground and change tests")
		}
	}
	brain, err := r.BotBrain(ctx, tenant, bot)
	if err != nil {
		return err
	}
	if brain != types.BotKindAI {
		return apperrors.ErrBadRequest(ctx).SetDetail("only an AI bot has a playbook")
	}
	return nil
}

// ListTests returns the bot's test cases to any active member.
func (s *BotPlaygroundService) ListTests(ctx context.Context, tenant, actor, bot string) ([]types.BotTestCase, *apperrors.Error) {
	var result []types.BotTestCase
	err := s.store.WithinBotPlaybooks(ctx, func(r repository.BotPlaybookStore) *apperrors.Error {
		if err := s.access(ctx, r, tenant, actor, bot, false); err != nil {
			return err
		}
		value, err := r.TestCases(ctx, tenant, bot)
		result = value
		return err
	})
	return result, err
}

// SaveTest creates (id empty) or replaces a test case; version is the case's version last read (0 for a new one).
func (s *BotPlaygroundService) SaveTest(ctx context.Context, tenant, actor, bot, id, name string, content types.BotTestCaseContent, version int64) (types.BotTestCase, *apperrors.Error) {
	name, problem := types.NormalizeBotTestName(name)
	if problem != nil {
		return types.BotTestCase{}, apperrors.ErrBadRequest(ctx).SetDetail(problem.Error())
	}
	content, problem = content.Normalize()
	if problem != nil {
		return types.BotTestCase{}, apperrors.ErrBadRequest(ctx).SetDetail(problem.Error())
	}
	if id != "" {
		if _, err := uuid.Parse(id); err != nil {
			return types.BotTestCase{}, apperrors.ErrBadRequest(ctx).SetDetail("valid test case ID required")
		}
	}
	var result types.BotTestCase
	err := s.store.WithinBotPlaybooks(ctx, func(r repository.BotPlaybookStore) *apperrors.Error {
		if err := s.access(ctx, r, tenant, actor, bot, true); err != nil {
			return err
		}
		now := s.now()
		if id == "" {
			existing, err := r.TestCases(ctx, tenant, bot)
			if err != nil {
				return err
			}
			if len(existing) >= types.BotTestCasesMax {
				return apperrors.ErrBadRequest(ctx).SetDetail("a bot can have at most 10 test cases")
			}
			result = types.BotTestCase{ID: uuid.NewString(), TenantID: tenant, BotID: bot, Name: name, Content: content, Version: 1, CreatedBy: actor, CreatedAt: now, UpdatedAt: now}
			return r.InsertTestCase(ctx, result)
		}
		current, err := r.TestCase(ctx, tenant, bot, id)
		if err != nil {
			return err
		}
		if current.Version != version {
			return apperrors.ErrConflict(ctx, "test case", "changed; refresh before retrying")
		}
		result = *current
		result.Name, result.Content, result.Version, result.UpdatedAt = name, content, current.Version+1, now
		return r.UpdateTestCase(ctx, result)
	})
	return result, err
}

// DeleteTest removes a test case at the version last read.
func (s *BotPlaygroundService) DeleteTest(ctx context.Context, tenant, actor, bot, id string, version int64) *apperrors.Error {
	if _, err := uuid.Parse(id); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid test case ID required")
	}
	return s.store.WithinBotPlaybooks(ctx, func(r repository.BotPlaybookStore) *apperrors.Error {
		if err := s.access(ctx, r, tenant, actor, bot, true); err != nil {
			return err
		}
		return r.DeleteTestCase(ctx, tenant, bot, id, version)
	})
}

// content returns the playbook content to run: the draft (falling back to the published version) or the published one.
func playgroundContent(ctx context.Context, playbook types.Playbook, which string) (types.PlaybookContent, *apperrors.Error) {
	switch which {
	case types.PlaygroundWhichActive:
		if playbook.Active != nil {
			return playbook.Active.Content, nil
		}
		return types.PlaybookContent{}, apperrors.ErrBadRequest(ctx).SetDetail("the bot has no published playbook")
	case types.PlaygroundWhichDraft, "":
		if playbook.Draft != nil {
			return playbook.Draft.Content, nil
		}
		if playbook.Active != nil {
			return playbook.Active.Content, nil
		}
		return types.PlaybookContent{}, apperrors.ErrBadRequest(ctx).SetDetail("the bot has no playbook yet")
	}
	return types.PlaybookContent{}, apperrors.ErrBadRequest(ctx).SetDetail("which must be draft or active")
}

// Run answers one sample message with the chosen version of the bot's playbook. Nothing is sent or stored.
func (s *BotPlaygroundService) Run(ctx context.Context, tenant, actor, bot string, input types.PlaygroundInput) (types.PlaygroundResult, *apperrors.Error) {
	content, problem := types.BotTestCaseContent{Conversation: input.Conversation, Message: input.Message, Expect: types.BotTestExpect{Route: types.BotTestRouteScript}}.Normalize()
	if problem != nil {
		return types.PlaygroundResult{}, apperrors.ErrBadRequest(ctx).SetDetail(problem.Error())
	}
	var playbook types.Playbook
	err := s.store.WithinBotPlaybooks(ctx, func(r repository.BotPlaybookStore) *apperrors.Error {
		if err := s.access(ctx, r, tenant, actor, bot, true); err != nil {
			return err
		}
		value, err := r.Playbook(ctx, tenant, bot, false)
		playbook = value
		return err
	})
	if err != nil {
		return types.PlaygroundResult{}, err
	}
	playbookContent, err := playgroundContent(ctx, playbook, input.Which)
	if err != nil {
		return types.PlaygroundResult{}, err
	}
	return s.simulate(ctx, tenant, playbookContent, content.Conversation, content.Message)
}

// simulate runs the decision core on a sample conversation.
func (s *BotPlaygroundService) simulate(ctx context.Context, tenant string, playbook types.PlaybookContent, conversation []types.BotTestTurn, text string) (types.PlaygroundResult, *apperrors.Error) {
	versions, err := s.scripts.ActiveScriptVersions(ctx, tenant)
	if err != nil {
		return types.PlaygroundResult{}, err
	}
	message := types.MessagingMessage{ID: "playground", Body: text, Direction: "inbound"}
	first := !slices.ContainsFunc(conversation, func(turn types.BotTestTurn) bool { return turn.Role == types.TestTurnCustomer })
	facts := ruleFacts{text: text, now: s.now(), first: func() bool { return first }}
	history := make([]types.AIHistoryItem, 0, len(conversation))
	for _, turn := range conversation {
		role := "assistant"
		if turn.Role == types.TestTurnCustomer {
			role = "user"
		}
		history = append(history, types.AIHistoryItem{Role: role, Text: turn.Text})
	}
	job := types.ReplyProposal{TenantID: tenant}
	plan, err := planReply(&playbook, facts, message, versions, types.BotKindAI, func(style replyStyle) (*types.ReplyCandidate, bool, *apperrors.Error) {
		if !s.allow(tenant) {
			return nil, false, apperrors.ErrTooManyRequests(ctx).SetDetail("the playground limit was reached; try again in a few minutes")
		}
		instructions, err := styleInstructions(ctx, s.instructions, tenant, style)
		if err != nil {
			return nil, false, err
		}
		request := buildAIRequest(job, message, history, versions, instructions)
		// The playground tries the playbook under test, so it uses that playbook's knowledge scope.
		request.KnowledgeTags = playbook.KnowledgeTagKeys()
		run, callErr := s.ai.Preview(ctx, request)
		switch {
		case errors.Is(callErr, types.ErrAIUnavailable):
			return handoffCandidate("ai_error", "ai_unreachable"), false, nil
		case callErr != nil:
			return handoffCandidate("ai_error", "ai_failed"), false, nil
		}
		candidate := aiCandidate(job, run, versions)
		candidate.CustomerIntent = types.ValidCustomerIntent(run.CustomerIntent)
		candidate.Simulated = run.Simulated
		return candidate, false, nil
	})
	if err != nil {
		return types.PlaygroundResult{}, err
	}
	c := plan.candidate
	if c.Source == types.SourceAI && containsInternalID(c.Text, c.CitedSourceIDs) {
		// The same guard as the bot's send action (owner decision B2).
		c.RequiresReview, c.Reason = true, ReasonInternalIDInText
	}
	return types.PlaygroundResult{ContentHash: playbook.Hash(), Route: c.Route, Text: c.Text, Reason: c.Reason, HandoffReason: c.HandoffReason,
		CustomerIntent: c.CustomerIntent, RequiresReview: c.RequiresReview, ScriptVersionID: c.ScriptVersionID, CitedSourceIDs: c.CitedSourceIDs,
		Rules: plan.rules, Simulated: c.Simulated}, nil
}

// checkCase compares a result with a test case's expectation and lists what does not match.
func checkCase(expect types.BotTestExpect, result types.PlaygroundResult) []types.BotTestFailure {
	failures := []types.BotTestFailure{}
	if expect.Route != "" && result.Route != expect.Route {
		failures = append(failures, types.BotTestFailure{Code: types.BotTestFailureRoute, Expected: expect.Route, Actual: result.Route})
	}
	if expect.Intent != "" && result.CustomerIntent != expect.Intent {
		failures = append(failures, types.BotTestFailure{Code: types.BotTestFailureIntent, Expected: expect.Intent, Actual: result.CustomerIntent})
	}
	if expect.RuleID != "" && !slices.Contains(result.Rules, expect.RuleID) {
		failures = append(failures, types.BotTestFailure{Code: types.BotTestFailureRule, Expected: expect.RuleID})
	}
	folded := " " + foldPhrase(result.Text) + " "
	for _, phrase := range expect.MustContain {
		if !strings.Contains(folded, " "+foldPhrase(phrase)+" ") {
			failures = append(failures, types.BotTestFailure{Code: types.BotTestFailureMissingPhrase, Expected: phrase})
		}
	}
	for _, phrase := range expect.MustNotContain {
		if strings.Contains(folded, " "+foldPhrase(phrase)+" ") {
			failures = append(failures, types.BotTestFailure{Code: types.BotTestFailureForbiddenPhrase, Expected: phrase})
		}
	}
	return failures
}

var (
	// groupedDigits matches a thousands separator between digits ("500.000", "1,250,000").
	groupedDigits = regexp.MustCompile(`(\d)[.,](\d{3})`)
	// digitLetter and letterDigit split a number from a unit written against it ("500000đ", "size41").
	digitLetter = regexp.MustCompile(`(\d)(\pL)`)
	letterDigit = regexp.MustCompile(`(\pL)(\d)`)
)

// foldPhrase is foldSearch for test phrases, with numbers compared as values: thousands separators are dropped and a
// unit written against a number becomes its own word, so "500000", "500.000" and "500.000đ" all match "500000đ".
func foldPhrase(value string) string {
	for previous := ""; previous != value; {
		previous, value = value, groupedDigits.ReplaceAllString(value, "$1$2")
	}
	value = letterDigit.ReplaceAllString(digitLetter.ReplaceAllString(value, "$1 $2"), "$1 $2")
	return foldSearch(value)
}

// RunTests runs every test case of the bot against the chosen version of its playbook. A run in which every case
// passes records the content hash as tested (owner decision B7); a failing run of the recorded hash clears it.
func (s *BotPlaygroundService) RunTests(ctx context.Context, tenant, actor, bot, which string) (types.BotTestRun, *apperrors.Error) {
	var playbook types.Playbook
	var cases []types.BotTestCase
	err := s.store.WithinBotPlaybooks(ctx, func(r repository.BotPlaybookStore) *apperrors.Error {
		if err := s.access(ctx, r, tenant, actor, bot, true); err != nil {
			return err
		}
		var err *apperrors.Error
		if playbook, err = r.Playbook(ctx, tenant, bot, false); err != nil {
			return err
		}
		cases, err = r.TestCases(ctx, tenant, bot)
		return err
	})
	if err != nil {
		return types.BotTestRun{}, err
	}
	content, err := playgroundContent(ctx, playbook, which)
	if err != nil {
		return types.BotTestRun{}, err
	}
	if len(cases) == 0 {
		return types.BotTestRun{}, apperrors.ErrBadRequest(ctx).SetDetail("the bot has no test cases")
	}
	run := types.BotTestRun{Which: which, ContentHash: content.Hash(), Results: make([]types.BotTestCaseResult, len(cases))}
	ctx, cancel := context.WithTimeout(ctx, playgroundRunTimeout)
	defer cancel()
	var wg sync.WaitGroup
	slots := make(chan struct{}, playgroundWorkers)
	for i, testCase := range cases {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			outcome := types.BotTestCaseResult{CaseID: testCase.ID, Name: testCase.Name}
			result, simErr := s.simulate(ctx, tenant, content, testCase.Content.Conversation, testCase.Content.Message)
			if simErr != nil {
				code := types.BotTestFailureRunError
				if simErr.GetHttpStatus() == http.StatusTooManyRequests {
					code = types.BotTestFailureRateLimited
				}
				outcome.Failures = []types.BotTestFailure{{Code: code}}
			} else {
				outcome.Result = result
				outcome.Failures = checkCase(testCase.Content.Expect, result)
			}
			outcome.Passed = len(outcome.Failures) == 0
			run.Results[i] = outcome
		}()
	}
	wg.Wait()
	run.Passed = true
	for _, outcome := range run.Results {
		run.Passed = run.Passed && outcome.Passed
	}
	recordErr := s.store.WithinBotPlaybooks(ctx, func(r repository.BotPlaybookStore) *apperrors.Error {
		if err := r.RecordTests(context.WithoutCancel(ctx), tenant, bot, run.ContentHash, run.Passed, s.now()); err != nil {
			return err
		}
		return r.Audit(ctx, tenant, actor, "bot_playbook.tests_run", "bot_playbook", bot, map[string]any{
			"content_hash": run.ContentHash, "which": which, "cases": len(run.Results), "passed": run.Passed})
	})
	if recordErr != nil {
		return types.BotTestRun{}, recordErr
	}
	run.Recorded = run.Passed
	return run, nil
}

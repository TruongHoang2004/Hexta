package service

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

type stubPreview struct {
	mu    sync.Mutex
	run   types.AIRun
	err   error
	calls []types.AIRunRequest
}

func (s *stubPreview) Preview(_ context.Context, request types.AIRunRequest) (types.AIRun, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, request)
	return s.run, s.err
}

func TestCheckCaseListsEveryMismatch(t *testing.T) {
	result := types.PlaygroundResult{Route: types.RouteAnswer, Text: "Dạ áo thun giá 199.000đ ạ", CustomerIntent: types.CustomerIntentPurchase, Rules: []string{"hint"}}
	if failures := checkCase(types.BotTestExpect{Route: "answer", Intent: "purchase", RuleID: "hint", MustContain: []string{"GIA 199.000đ", "ao thun"}, MustNotContain: []string{"hoàn tiền"}}, result); len(failures) != 0 {
		t.Fatalf("expected a pass: %v", failures)
	}
	failures := checkCase(types.BotTestExpect{Route: "handoff", Intent: "after_sales", RuleID: "other", MustContain: []string{"freeship"}, MustNotContain: []string{"áo thun"}}, result)
	want := []types.BotTestFailure{
		{Code: types.BotTestFailureRoute, Expected: "handoff", Actual: "answer"},
		{Code: types.BotTestFailureIntent, Expected: "after_sales", Actual: "purchase"},
		{Code: types.BotTestFailureRule, Expected: "other"},
		{Code: types.BotTestFailureMissingPhrase, Expected: "freeship"},
		{Code: types.BotTestFailureForbiddenPhrase, Expected: "áo thun"},
	}
	if !slices.Equal(failures, want) {
		t.Fatalf("every expectation fails, with codes the web words: %+v", failures)
	}
	// Whole words only: "gi" is not "giá".
	if failures := checkCase(types.BotTestExpect{MustContain: []string{"gi"}}, result); len(failures) != 1 {
		t.Fatalf("whole words: %v", failures)
	}
}

// Numbers compare as values: thousands separators are ignored and a unit written against a number is its own word.
func TestCheckCaseMatchesNumbersWithUnitsAndSeparators(t *testing.T) {
	result := types.PlaygroundResult{Route: types.RouteAnswer, Text: "Giày sneaker giá 500000đ, combo 1.250.000 VND, size41."}
	for _, phrase := range []string{"500000", "500.000", "500.000đ", "500000 đ", "1250000", "1,250,000 vnd", "size 41", "41"} {
		if failures := checkCase(types.BotTestExpect{MustContain: []string{phrase}}, result); len(failures) != 0 {
			t.Fatalf("%q should match: %+v", phrase, failures)
		}
	}
	for _, phrase := range []string{"50000", "500", "125"} {
		if failures := checkCase(types.BotTestExpect{MustContain: []string{phrase}}, result); len(failures) != 1 {
			t.Fatalf("%q is another number: %+v", phrase, failures)
		}
	}
}

func TestBotTestCaseValidation(t *testing.T) {
	good := types.BotTestCaseContent{Conversation: []types.BotTestTurn{{Role: "customer", Text: " hi "}, {Role: "shop", Text: "  "}}, Message: " hoàn tiền ",
		Expect: types.BotTestExpect{Route: "handoff", MustContain: []string{" ", "x"}}}
	out, problem := good.Normalize()
	if problem != nil || len(out.Conversation) != 1 || out.Message != "hoàn tiền" || len(out.Expect.MustContain) != 1 {
		t.Fatalf("normalized: %+v %v", out, problem)
	}
	for name, mutate := range map[string]func(*types.BotTestCaseContent){
		"no message":       func(c *types.BotTestCaseContent) { c.Message = " " },
		"bad role":         func(c *types.BotTestCaseContent) { c.Conversation[0].Role = "bot" },
		"no expectation":   func(c *types.BotTestCaseContent) { c.Expect = types.BotTestExpect{} },
		"bad route":        func(c *types.BotTestCaseContent) { c.Expect.Route = "sell" },
		"bad intent":       func(c *types.BotTestCaseContent) { c.Expect.Intent = "refund" },
		"braces":           func(c *types.BotTestCaseContent) { c.Message = "giá {x}" },
		"too many phrases": func(c *types.BotTestCaseContent) { c.Expect.MustContain = strings.Split("a,b,c,d,e,f", ",") },
	} {
		content := good
		content.Conversation = append([]types.BotTestTurn{}, good.Conversation...)
		mutate(&content)
		if _, problem := content.Normalize(); problem == nil {
			t.Errorf("%s: expected a problem", name)
		}
	}
}

func TestPlaygroundLimiterBoundsAICallsPerWorkspace(t *testing.T) {
	s := newBotPlaygroundService(nil, nil, nil, nil)
	at := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return at }
	for i := 0; i < playgroundWindowCalls; i++ {
		if !s.allow("t1") {
			t.Fatalf("call %d must be allowed", i)
		}
	}
	if s.allow("t1") || !s.allow("t2") {
		t.Fatal("the limit is per workspace")
	}
	at = at.Add(playgroundWindow + time.Second)
	if !s.allow("t1") {
		t.Fatal("the window slides")
	}
}

func playgroundFixture(t *testing.T, b botFixture, preview *stubPreview) (*BotPlaygroundService, *BotPlaybookService, string) {
	t.Helper()
	store := repository.NewBotPlaybookRepository(b.db)
	bot := scanID(t, b, `SELECT id FROM bots WHERE tenant_id = ? AND is_default`, b.tenant)
	return newBotPlaygroundService(store, b.scripts, b.instructions, preview), NewBotPlaybookService(store), bot
}

func refundContent() types.PlaybookContent {
	content := playbookDraft("em")
	content.Rules = []types.PlaybookRule{{ID: "refund", Enabled: true, When: types.PlaybookRuleWhen{Keywords: []string{"hoan tien"}}, Then: types.PlaybookRuleThen{Action: types.RuleActionHandoff}}}
	return content
}

func TestPlaygroundShowsWhatTheBotWouldDo(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeAutoSend)
	ctx := context.Background()
	preview := &stubPreview{run: types.AIRun{Route: "clarify", Text: "Dạ anh/chị cần mẫu nào ạ?", CustomerIntent: "purchase"}}
	playground, playbooks, bot := playgroundFixture(t, b, preview)

	// No playbook yet; members cannot use the playground.
	_, err := playground.Run(ctx, b.tenant, b.owner, bot, types.PlaygroundInput{Message: "hi"})
	requireSalesStatus(t, err, http.StatusBadRequest)
	if _, err := playbooks.SaveDraft(ctx, b.tenant, b.owner, bot, types.PlaybookDraftInput{Content: refundContent()}); err != nil {
		t.Fatal(err)
	}
	_, err = playground.Run(ctx, b.tenant, b.sale, bot, types.PlaygroundInput{Message: "hi"})
	requireSalesStatus(t, err, http.StatusForbidden)
	_, err = playground.Run(ctx, b.tenant, b.owner, bot, types.PlaygroundInput{Which: "active", Message: "hi"})
	requireSalesStatus(t, err, http.StatusBadRequest) // nothing published

	// A rule answers without the AI.
	result, err := playground.Run(ctx, b.tenant, b.owner, bot, types.PlaygroundInput{Message: "cho em hoàn tiền"})
	if err != nil || result.Route != types.RouteHandoff || len(result.Rules) != 1 || result.Rules[0] != "refund" || len(preview.calls) != 0 || len(result.ContentHash) != 64 {
		t.Fatalf("rule result: %+v %v", result, err)
	}
	// Otherwise the AI previews with the draft's style and the conversation.
	result, err = playground.Run(ctx, b.tenant, b.owner, bot, types.PlaygroundInput{Message: "có mẫu mới không",
		Conversation: []types.BotTestTurn{{Role: "customer", Text: "chào shop"}, {Role: "shop", Text: "Dạ chào anh/chị"}}})
	if err != nil || result.Route != types.RouteClarify || result.CustomerIntent != types.CustomerIntentPurchase || len(preview.calls) != 1 {
		t.Fatalf("ai result: %+v %v", result, err)
	}
	call := preview.calls[0]
	if len(call.History) != 2 || call.History[0].Role != "user" || call.History[1].Role != "assistant" || !strings.Contains(strings.Join(call.Constraints, "\n"), `Refer to yourself as "em".`) {
		t.Fatalf("request: %+v", call)
	}
	// Internal identifiers wait for review here too; an unreachable AI is a handoff, not an error.
	preview.run = types.AIRun{Route: "generate", Text: "Dạ order:abc12345 đang giao", CitedSourceIDs: []string{"tool:order:abc12345"}}
	if result, err = playground.Run(ctx, b.tenant, b.owner, bot, types.PlaygroundInput{Message: "đơn em đâu"}); err != nil || result.Reason != ReasonInternalIDInText || !result.RequiresReview {
		t.Fatalf("internal id: %+v %v", result, err)
	}
	preview.err = errors.New("down")
	if result, err = playground.Run(ctx, b.tenant, b.owner, bot, types.PlaygroundInput{Message: "đơn em đâu"}); err != nil || result.Route != types.RouteHandoff {
		t.Fatalf("down: %+v %v", result, err)
	}
	// The workspace limit applies to AI calls only.
	playground.calls[b.tenant] = make([]time.Time, playgroundWindowCalls)
	for i := range playground.calls[b.tenant] {
		playground.calls[b.tenant][i] = time.Now().UTC()
	}
	_, err = playground.Run(ctx, b.tenant, b.owner, bot, types.PlaygroundInput{Message: "có mẫu mới không"})
	requireSalesStatus(t, err, http.StatusTooManyRequests)
	if _, err = playground.Run(ctx, b.tenant, b.owner, bot, types.PlaygroundInput{Message: "hoàn tiền"}); err != nil {
		t.Fatalf("a rule answer costs nothing: %v", err)
	}
}

func TestTestCasesRunAndGateAutomaticAIAnswers(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeAutoSend)
	ctx := context.Background()
	b.reviewAnswers(t, int(types.AutoAnswerMinReviewed), 0) // readiness first, before any playbook exists
	preview := &stubPreview{}
	playground, playbooks, bot := playgroundFixture(t, b, preview)
	hold := func(name string) types.BotTestCaseContent {
		return types.BotTestCaseContent{Message: "cho em hoàn tiền", Expect: types.BotTestExpect{Route: "handoff", RuleID: "refund"}}
	}

	// Test case CRUD: owner writes, members read, versions guard updates.
	if _, err := playground.SaveTest(ctx, b.tenant, b.sale, bot, "", "hoàn tiền", hold(""), 0); err == nil || err.HTTPStatus != http.StatusForbidden {
		t.Fatalf("members cannot write tests: %v", err)
	}
	created, err := playground.SaveTest(ctx, b.tenant, b.owner, bot, "", "hoàn tiền", hold(""), 0)
	if err != nil || created.Version != 1 {
		t.Fatalf("create: %+v %v", created, err)
	}
	if _, err := playground.SaveTest(ctx, b.tenant, b.owner, bot, created.ID, "hoàn tiền 2", hold(""), 7); err == nil || err.HTTPStatus != http.StatusConflict {
		t.Fatalf("stale update: %v", err)
	}
	if updated, err := playground.SaveTest(ctx, b.tenant, b.owner, bot, created.ID, "hoàn tiền 2", hold(""), 1); err != nil || updated.Version != 2 || updated.Name != "hoàn tiền 2" {
		t.Fatalf("update: %+v %v", updated, err)
	}
	if list, err := playground.ListTests(ctx, b.tenant, b.sale, bot); err != nil || len(list) != 1 {
		t.Fatalf("members read: %+v %v", list, err)
	}
	for i := 1; i < types.BotTestCasesMax; i++ {
		if _, err := playground.SaveTest(ctx, b.tenant, b.owner, bot, "", "case", hold(""), 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := playground.SaveTest(ctx, b.tenant, b.owner, bot, "", "one too many", hold(""), 0); err == nil || err.HTTPStatus != http.StatusBadRequest {
		t.Fatalf("at most 10 cases: %v", err)
	}
	for _, c := range mustTests(t, playground, b, bot)[1:] {
		if err := playground.DeleteTest(ctx, b.tenant, b.owner, bot, c.ID, c.Version); err != nil {
			t.Fatal(err)
		}
	}

	// Publish a playbook: now the bot has one, and automatic AI answers need it to pass the tests.
	draft, err := playbooks.SaveDraft(ctx, b.tenant, b.owner, bot, types.PlaybookDraftInput{Content: refundContent()})
	if err != nil {
		t.Fatal(err)
	}
	published, err := playbooks.PublishDraft(ctx, b.tenant, b.owner, bot, draft.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, aerr := b.optIn(t, true); aerr == nil || aerr.HTTPStatus != http.StatusConflict || !strings.Contains(aerr.Message, "test cases") {
		t.Fatalf("untested playbook blocks the opt-in: %v", aerr)
	}
	run, err := playground.RunTests(ctx, b.tenant, b.owner, bot, "active")
	if err != nil || !run.Passed || !run.Recorded || len(run.Results) != 1 || run.ContentHash != published.Active.ContentHash {
		t.Fatalf("passing run: %+v %v", run, err)
	}
	if read, _ := playbooks.Get(ctx, b.tenant, b.owner, bot); read.TestsContentHash != published.Active.ContentHash || read.TestsPassedAt == nil || read.Version != published.Version {
		t.Fatalf("recorded without a version change: %+v", read)
	}
	if _, aerr := b.optIn(t, true); aerr != nil {
		t.Fatalf("a tested playbook allows the opt-in: %v", aerr)
	}

	// While the bot sends AI answers by itself a new version must pass first.
	changed := refundContent()
	changed.Persona.Tone = "casual"
	next, err := playbooks.SaveDraft(ctx, b.tenant, b.owner, bot, types.PlaybookDraftInput{Content: changed, ExpectedVersion: published.Version})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := playbooks.PublishDraft(ctx, b.tenant, b.owner, bot, next.Version); err == nil || err.HTTPStatus != http.StatusConflict {
		t.Fatalf("untested draft cannot replace the live playbook: %v", err)
	}
	if run, err := playground.RunTests(ctx, b.tenant, b.owner, bot, "draft"); err != nil || !run.Passed {
		t.Fatalf("draft run: %+v %v", run, err)
	}
	if _, err := playbooks.PublishDraft(ctx, b.tenant, b.owner, bot, next.Version); err != nil {
		t.Fatalf("a tested draft publishes: %v", err)
	}

	// A failing case clears the recorded hash.
	failing := hold("")
	failing.Expect.Route = "script"
	only := mustTests(t, playground, b, bot)[0]
	if _, err := playground.SaveTest(ctx, b.tenant, b.owner, bot, only.ID, only.Name, failing, only.Version); err != nil {
		t.Fatal(err)
	}
	run, err = playground.RunTests(ctx, b.tenant, b.owner, bot, "active")
	if err != nil || run.Passed || run.Recorded || len(run.Results[0].Failures) != 1 || run.Results[0].Failures[0].Code != types.BotTestFailureRoute ||
		run.Results[0].Failures[0].Expected != "script" {
		t.Fatalf("failing run: %+v %v", run, err)
	}
	if read, _ := playbooks.Get(ctx, b.tenant, b.owner, bot); read.TestsContentHash != "" {
		t.Fatalf("a failing run clears the tested hash: %+v", read)
	}
}

func mustTests(t *testing.T, playground *BotPlaygroundService, b botFixture, bot string) []types.BotTestCase {
	t.Helper()
	list, err := playground.ListTests(context.Background(), b.tenant, b.owner, bot)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// Owner decision B4: the owner can allow a member to configure bots; the grant covers playbooks, the playground and
// tests only, and it ends with the membership.
func TestBotConfigureGrantLetsAMemberEditPlaybooks(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	ctx := context.Background()
	preview := &stubPreview{run: types.AIRun{Route: "clarify", Text: "Dạ ạ?"}}
	playground, playbooks, bot := playgroundFixture(t, b, preview)

	if access, err := playbooks.Access(ctx, b.tenant, b.sale); err != nil || access.CanConfigure || access.Owner {
		t.Fatalf("a plain member: %+v %v", access, err)
	}
	if access, err := playbooks.Access(ctx, b.tenant, b.owner); err != nil || !access.CanConfigure || !access.Owner {
		t.Fatalf("the owner: %+v %v", access, err)
	}
	_, err := playbooks.SaveDraft(ctx, b.tenant, b.sale, bot, types.PlaybookDraftInput{Content: playbookDraft("em")})
	requireSalesStatus(t, err, http.StatusForbidden)
	requireSalesStatus(t, playbooks.SetGrant(ctx, b.tenant, b.sale, b.peer, true), http.StatusForbidden) // only the owner grants
	requireSalesStatus(t, playbooks.SetGrant(ctx, b.tenant, b.owner, "stranger", true), http.StatusNotFound)

	if err := playbooks.SetGrant(ctx, b.tenant, b.owner, b.sale, true); err != nil {
		t.Fatal(err)
	}
	if err := playbooks.SetGrant(ctx, b.tenant, b.owner, b.sale, true); err != nil {
		t.Fatalf("granting twice is a no-op: %v", err)
	}
	if grants, err := playbooks.Grants(ctx, b.tenant, b.owner); err != nil || len(grants) != 1 || grants[0].UserID != b.sale || grants[0].GrantedBy != b.owner {
		t.Fatalf("grants: %+v %v", grants, err)
	}
	if _, err := playbooks.Grants(ctx, b.tenant, b.sale); err == nil || err.HTTPStatus != http.StatusForbidden {
		t.Fatalf("only the owner lists grants: %v", err)
	}
	if access, _ := playbooks.Access(ctx, b.tenant, b.sale); !access.CanConfigure || access.Owner {
		t.Fatalf("a granted member: %+v", access)
	}

	saved, err := playbooks.SaveDraft(ctx, b.tenant, b.sale, bot, types.PlaybookDraftInput{Content: playbookDraft("em")})
	if err != nil {
		t.Fatalf("a granted member edits the draft: %v", err)
	}
	if _, err := playbooks.PublishDraft(ctx, b.tenant, b.sale, bot, saved.Version); err != nil {
		t.Fatalf("and publishes it: %v", err)
	}
	if _, err := playground.Run(ctx, b.tenant, b.sale, bot, types.PlaygroundInput{Which: "active", Message: "có mẫu nào không"}); err != nil {
		t.Fatalf("and uses the playground: %v", err)
	}
	// The grant does not reach bot, inbox or reply-mode settings.
	if _, err := b.settings.UpdateBot(ctx, b.tenant, b.sale, bot, types.BotInput{Name: "X", Enabled: true, ReviewRequired: true}); err == nil || err.HTTPStatus != http.StatusForbidden {
		t.Fatalf("bot settings stay owner-only: %v", err)
	}
	// Revoking ends it; so does losing the membership.
	if err := playbooks.SetGrant(ctx, b.tenant, b.owner, b.sale, false); err != nil {
		t.Fatal(err)
	}
	_, err = playbooks.SaveDraft(ctx, b.tenant, b.sale, bot, types.PlaybookDraftInput{Content: playbookDraft("mình"), ExpectedVersion: 3})
	requireSalesStatus(t, err, http.StatusForbidden)
	if err := playbooks.SetGrant(ctx, b.tenant, b.owner, b.peer, true); err != nil {
		t.Fatal(err)
	}
	if err := b.db.Exec(`DELETE FROM tenant_members WHERE tenant_id = ? AND user_id = ?`, b.tenant, b.peer).Error; err != nil {
		t.Fatal(err)
	}
	if grants, _ := playbooks.Grants(ctx, b.tenant, b.owner); len(grants) != 0 {
		t.Fatalf("a removed member loses the grant: %+v", grants)
	}
}

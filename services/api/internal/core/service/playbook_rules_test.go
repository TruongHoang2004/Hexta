package service

import (
	"context"
	"strings"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

func rule(id, action string, when types.PlaybookRuleWhen) types.PlaybookRule {
	then := types.PlaybookRuleThen{Action: action}
	switch action {
	case types.RuleActionInstruct:
		then.Text = "Nhắc khách freeship đơn từ 500k"
	case types.RuleActionReplyScript:
		then.ScriptID = uuid.NewString()
	}
	return types.PlaybookRule{ID: id, Enabled: true, When: when, Then: then}
}

// Saigon opening hours, Monday to Saturday 08:00–21:00.
var shopHours = &types.PlaybookHours{Timezone: "Asia/Ho_Chi_Minh", Days: []int{1, 2, 3, 4, 5, 6}, Open: "08:00", Close: "21:00"}

func TestOutsideHours(t *testing.T) {
	saigon, _ := time.LoadLocation("Asia/Ho_Chi_Minh")
	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, 12, day, hour, minute, 0, 0, saigon).UTC()
	} // 2026-12-07 is a Monday
	for name, tc := range map[string]struct {
		at      time.Time
		outside bool
	}{
		"monday open":         {at(7, 8, 0), false},
		"monday before open":  {at(7, 7, 59), true},
		"monday at close":     {at(7, 21, 0), true},
		"saturday afternoon":  {at(12, 15, 30), false},
		"sunday is closed":    {at(13, 10, 0), true},
		"utc evening is late": {time.Date(2026, 12, 7, 14, 30, 0, 0, time.UTC), true}, // 21:30 in Saigon
	} {
		if got := outsideHours(*shopHours, tc.at); got != tc.outside {
			t.Errorf("%s: outside=%v", name, got)
		}
	}
}

func TestMatchRulesStagesAndConditions(t *testing.T) {
	first := false
	facts := ruleFacts{text: "Shop ơi ĐỔI SIZE được không", now: time.Date(2026, 12, 7, 3, 0, 0, 0, time.UTC), first: func() bool { return first }}
	content := &types.PlaybookContent{Hours: shopHours, Rules: []types.PlaybookRule{
		rule("kw", types.RuleActionHandoff, types.PlaybookRuleWhen{Keywords: []string{"doi size"}}),
		rule("off", types.RuleActionHandoff, types.PlaybookRuleWhen{Keywords: []string{"doi size"}}),
		rule("hint", types.RuleActionInstruct, types.PlaybookRuleWhen{Keywords: []string{"size"}}),
		rule("review", types.RuleActionRequireReview, types.PlaybookRuleWhen{FirstMessage: true}),
		rule("night", types.RuleActionHandoff, types.PlaybookRuleWhen{OutsideHours: true}),
		rule("media", types.RuleActionHandoff, types.PlaybookRuleWhen{HasMedia: true}),
		rule("after", types.RuleActionHandoff, types.PlaybookRuleWhen{Intents: []string{types.CustomerIntentAfterSales}}),
	}}
	content.Rules[1].Enabled = false

	// 03:00 UTC is 10:00 in Saigon (open). Keyword match ignores case and diacritics; the disabled rule never fires.
	before := matchRules(content, facts, false, "")
	if len(before.terminal) != 1 || before.terminal[0].ID != "kw" || len(before.instructions) != 1 || before.review {
		t.Fatalf("before the AI: %+v", before)
	}
	first = true
	if !matchRules(content, facts, false, "").review {
		t.Fatal("first message rule")
	}
	// Intent rules only run on the AI's candidate, and only for their intent.
	if after := matchRules(content, facts, true, types.CustomerIntentPurchase); len(after.terminal) != 0 {
		t.Fatalf("purchase: %+v", after)
	}
	if after := matchRules(content, facts, true, types.CustomerIntentAfterSales); len(after.terminal) != 1 || after.terminal[0].ID != "after" {
		t.Fatalf("after sales: %+v", after)
	}
	// "size" must be a whole word: "sizes" does not match; night and media rules need their facts.
	facts = ruleFacts{text: "sizes", media: true, now: time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)}
	got := matchRules(content, facts, false, "")
	if len(got.instructions) != 0 || len(got.terminal) != 2 || got.terminal[0].ID != "night" || got.terminal[1].ID != "media" {
		t.Fatalf("night with media: %+v", got)
	}
	if matchRules(nil, facts, false, "").terminal != nil {
		t.Fatal("no playbook, no rules")
	}
}

func TestRuleCandidateUsesOnlyActiveScripts(t *testing.T) {
	reply := rule("r", types.RuleActionReplyScript, types.PlaybookRuleWhen{HasMedia: true})
	versions := []types.ActiveScriptVersion{{ScriptID: reply.Then.ScriptID, VersionID: "v1", Content: types.ScriptContent{Answer: "Shop đã nhận ảnh ạ"}}}
	if candidate := ruleCandidate(reply, versions); candidate == nil || candidate.ScriptVersionID != "v1" || candidate.Text != "Shop đã nhận ảnh ạ" || candidate.Reason != ReasonPlaybookRule {
		t.Fatalf("active script: %+v", candidate)
	}
	// An inactive script skips the rule and the next terminal rule applies.
	handoff := rule("h", types.RuleActionHandoff, types.PlaybookRuleWhen{HasMedia: true})
	if candidate, id := firstTerminal([]types.PlaybookRule{reply, handoff}, nil); candidate == nil || id != "h" || candidate.Route != types.RouteHandoff || candidate.HandoffReason != "business_review" {
		t.Fatalf("fallthrough: %+v", candidate)
	}
}

func TestPlaybookRuleValidation(t *testing.T) {
	base := func(rules ...types.PlaybookRule) types.PlaybookContent {
		return types.PlaybookContent{SchemaVersion: types.PlaybookSchemaVersion, Hours: shopHours, Rules: rules}
	}
	valid, problem := base(rule("", types.RuleActionHandoff, types.PlaybookRuleWhen{Keywords: []string{" hoàn tiền ", ""}}),
		rule("", types.RuleActionRequireReview, types.PlaybookRuleWhen{Intents: []string{"purchase", "purchase"}})).Normalize()
	if problem != nil || valid.Rules[0].ID != "rule_1" || valid.Rules[1].ID != "rule_2" || len(valid.Rules[0].When.Keywords) != 1 || len(valid.Rules[1].When.Intents) != 1 {
		t.Fatalf("normalized: %+v %v", valid.Rules, problem)
	}
	noHours := base(rule("n", types.RuleActionHandoff, types.PlaybookRuleWhen{OutsideHours: true}))
	noHours.Hours = nil
	for name, content := range map[string]types.PlaybookContent{
		"no condition":         base(rule("a", types.RuleActionHandoff, types.PlaybookRuleWhen{})),
		"unknown action":       base(rule("a", "sell", types.PlaybookRuleWhen{HasMedia: true})),
		"unknown intent":       base(rule("a", types.RuleActionHandoff, types.PlaybookRuleWhen{Intents: []string{"refund"}})),
		"instruct with intent": base(rule("a", types.RuleActionInstruct, types.PlaybookRuleWhen{Intents: []string{"purchase"}})),
		"reply without script": base(types.PlaybookRule{ID: "a", When: types.PlaybookRuleWhen{HasMedia: true}, Then: types.PlaybookRuleThen{Action: types.RuleActionReplyScript}}),
		"duplicate ids":        base(rule("a", types.RuleActionHandoff, types.PlaybookRuleWhen{HasMedia: true}), rule("a", types.RuleActionHandoff, types.PlaybookRuleWhen{HasMedia: true})),
		"outside hours, none":  noHours,
		"bad time zone":        {SchemaVersion: 1, Hours: &types.PlaybookHours{Timezone: "Mars/Base", Days: []int{1}, Open: "08:00", Close: "21:00"}},
		"close before open":    {SchemaVersion: 1, Hours: &types.PlaybookHours{Timezone: "UTC", Days: []int{1}, Open: "21:00", Close: "08:00"}},
		"day out of range":     {SchemaVersion: 1, Hours: &types.PlaybookHours{Timezone: "UTC", Days: []int{0}, Open: "08:00", Close: "21:00"}},
	} {
		if _, problem := content.Normalize(); problem == nil {
			t.Errorf("%s: expected a problem", name)
		}
	}
}

// publishPlaybook publishes content as the default bot's playbook and wires the router to read it.
func (b botFixture) publishPlaybook(t *testing.T, content types.PlaybookContent) {
	t.Helper()
	ctx := context.Background()
	playbooks := NewBotPlaybookService(repository.NewBotPlaybookRepository(b.db))
	b.router.UsePlaybooks(playbooks)
	bot := scanID(t, b, `SELECT id FROM bots WHERE tenant_id = ? AND is_default`, b.tenant)
	current, err := playbooks.Get(ctx, b.tenant, b.owner, bot)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := playbooks.SaveDraft(ctx, b.tenant, b.owner, bot, types.PlaybookDraftInput{Content: content, ExpectedVersion: current.Version})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := playbooks.PublishDraft(ctx, b.tenant, b.owner, bot, saved.Version); err != nil {
		t.Fatal(err)
	}
}

func TestPlaybookRulesDecideTheBotsReply(t *testing.T) {
	b := newBotFixture(t, setupBotAuto)
	media := b.activeScript(t, "zzz-media", "Dạ shop đã nhận ảnh, nhân viên xem ngay ạ")
	b.activeScript(t, "phí ship", "Phí ship 30k toàn quốc ạ")
	content := types.PlaybookContent{SchemaVersion: types.PlaybookSchemaVersion, Rules: []types.PlaybookRule{
		{ID: "refund", Enabled: true, When: types.PlaybookRuleWhen{Keywords: []string{"hoan tien"}}, Then: types.PlaybookRuleThen{Action: types.RuleActionHandoff}},
		{ID: "photo", Enabled: true, When: types.PlaybookRuleWhen{HasMedia: true}, Then: types.PlaybookRuleThen{Action: types.RuleActionReplyScript, ScriptID: media.ScriptID}},
		{ID: "ship", Enabled: true, When: types.PlaybookRuleWhen{Keywords: []string{"ship"}}, Then: types.PlaybookRuleThen{Action: types.RuleActionRequireReview}},
		{ID: "hint", Enabled: true, When: types.PlaybookRuleWhen{Keywords: []string{"ao"}}, Then: types.PlaybookRuleThen{Action: types.RuleActionInstruct, Text: "Gợi ý thêm quần phối cùng"}},
		{ID: "after", Enabled: true, When: types.PlaybookRuleWhen{Intents: []string{types.CustomerIntentAfterSales}}, Then: types.PlaybookRuleThen{Action: types.RuleActionHandoff}},
	}}
	b.publishPlaybook(t, content)

	// A keyword handoff happens before the AI is asked (diacritics ignored).
	// The bot's session closes (handed_off) and the thread waits for the team with the reason.
	refund := b.customer(t, "c-refund", "cho em hoàn tiền")
	b.route(t)
	b.requireThread(t, "refund handoff", refund.ThreadID, types.ThreadWaiting, "business_review")
	if turn := b.turnOf(t, refund.ThreadID); turn.Open() || turn.CloseCause != types.TurnCloseHandedOff || turn.HandoffReason != "business_review" || len(b.ai.started) != 0 {
		t.Fatalf("refund handoff: %+v, runs %d", turn, len(b.ai.started))
	}

	// require_review keeps a matching script answer as a draft even in auto_send.
	ship := b.customer(t, "c-ship", "phí ship")
	b.route(t)
	if proposals := b.proposals(t, b.turnOf(t, ship.ThreadID).ID); len(proposals) != 1 || proposals[0].Status != types.ProposalPending || len(outbound(b.detail(t, ship.ThreadID))) != 0 {
		t.Fatalf("reviewed script: %+v", proposals)
	}

	// An instruct rule reaches the AI with the playbook; an after-sales intent hands the AI's answer to staff and
	// labels the conversation.
	b.ai.run = types.AIRun{Route: "clarify", Text: "Dạ anh/chị cần mẫu áo nào ạ?", CustomerIntent: types.CustomerIntentAfterSales}
	shirt := b.customer(t, "c-shirt", "áo em mua hôm qua bị lỗi")
	b.route(t)
	if len(b.ai.started) != 1 || !strings.Contains(strings.Join(b.ai.started[0].Constraints, "\n"), "For this message: Gợi ý thêm quần phối cùng") {
		t.Fatalf("instruct: %+v", b.ai.started)
	}
	b.requireThread(t, "after-sales handoff", shirt.ThreadID, types.ThreadWaiting, "business_review")
	if turn := b.turnOf(t, shirt.ThreadID); turn.CloseCause != types.TurnCloseHandedOff || turn.CustomerIntent != types.CustomerIntentAfterSales || len(outbound(b.detail(t, shirt.ThreadID))) != 0 {
		t.Fatalf("after-sales handoff with label: %+v", turn)
	}

	// A purchase intent does not match the rule: the AI's clarifying question is sent, and the turn is labeled.
	b.ai.run = types.AIRun{Route: "clarify", Text: "Dạ anh/chị cần mẫu nào ạ?", CustomerIntent: "purchase"}
	buy := b.customer(t, "c-buy", "cho mình hỏi mẫu mới")
	b.route(t)
	if turn := b.turnOf(t, buy.ThreadID); !turn.BotSession() || turn.CustomerIntent != types.CustomerIntentPurchase || len(outbound(b.detail(t, buy.ThreadID))) != 1 {
		t.Fatalf("purchase: %+v", turn)
	}
}

type stubScripts []types.ActiveScriptVersion

func (s stubScripts) ActiveScriptVersions(context.Context, string) ([]types.ActiveScriptVersion, *apperrors.Error) {
	return s, nil
}

func TestPlaybookRuleAnswersMediaWithAScript(t *testing.T) {
	ctx := context.Background()
	reply := rule("photo", types.RuleActionReplyScript, types.PlaybookRuleWhen{HasMedia: true})
	scripts := stubScripts{{ScriptID: reply.Then.ScriptID, VersionID: "v-photo", Content: types.ScriptContent{Answer: "Dạ shop đã nhận ảnh ạ"}}}
	ai := &fakeAI{}
	router := NewReplyRouterService(noHistory{}, scripts, stubInstructions{}, ai)
	job := types.ReplyProposal{ID: "job", TenantID: "tenant", TurnID: "turn", BotAgentID: "bot-agent"}
	photo := types.MessagingMessage{ID: "m1", ContentType: types.ContentMedia}

	// Without a playbook, media goes to staff.
	if candidate, _, err := router.decide(ctx, job, photo); err != nil || candidate.Route != types.RouteHandoff {
		t.Fatalf("no playbook: %+v %v", candidate, err)
	}
	router.UsePlaybooks(&stubPlaybooks{content: &types.PlaybookContent{SchemaVersion: 1, Rules: []types.PlaybookRule{reply}}})
	candidate, wait, err := router.decide(ctx, job, photo)
	if err != nil || wait || candidate.Route != types.RouteScript || candidate.ScriptVersionID != "v-photo" || candidate.Reason != ReasonPlaybookRule || len(ai.started) != 0 {
		t.Fatalf("media rule: %+v %v", candidate, err)
	}
}

func TestSaveDraftRejectsRulesNamingUnknownScripts(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	playbooks := NewBotPlaybookService(repository.NewBotPlaybookRepository(b.db))
	bot := scanID(t, b, `SELECT id FROM bots WHERE tenant_id = ? AND is_default`, b.tenant)
	content := types.PlaybookContent{SchemaVersion: types.PlaybookSchemaVersion, Rules: []types.PlaybookRule{
		{ID: "photo", Enabled: true, When: types.PlaybookRuleWhen{HasMedia: true}, Then: types.PlaybookRuleThen{Action: types.RuleActionReplyScript, ScriptID: uuid.NewString()}},
	}}
	_, err := playbooks.SaveDraft(context.Background(), b.tenant, b.owner, bot, types.PlaybookDraftInput{Content: content})
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("unknown script: %v", err)
	}
}

// The decision records which playbook content and rules shaped it (tenant bot customization P4).
func TestPlanReplyTracesTheRulesAndPlaybook(t *testing.T) {
	content := &types.PlaybookContent{SchemaVersion: 1, Rules: []types.PlaybookRule{
		rule("hint", types.RuleActionInstruct, types.PlaybookRuleWhen{Keywords: []string{"ao"}}),
		rule("after", types.RuleActionHandoff, types.PlaybookRuleWhen{Intents: []string{types.CustomerIntentAfterSales}}),
	}}
	message := types.MessagingMessage{ID: "m", Body: "áo em mua bị lỗi"}
	facts := ruleFacts{text: message.Body, now: time.Now()}
	ask := func(replyStyle) (*types.ReplyCandidate, bool, *apperrors.Error) {
		return &types.ReplyCandidate{Route: types.RouteClarify, Source: types.SourceAI, Text: "Dạ?", CustomerIntent: types.CustomerIntentAfterSales}, false, nil
	}
	plan, err := planReply(content, facts, message, nil, ask)
	if err != nil || plan.candidate.Route != types.RouteHandoff || plan.candidate.PlaybookHash != content.Hash() ||
		len(plan.candidate.RuleIDs) != 2 || plan.candidate.RuleIDs[0] != "hint" || plan.candidate.RuleIDs[1] != "after" {
		t.Fatalf("trace: %+v %v", plan.candidate, err)
	}
	// Without a playbook there is nothing to trace.
	plan, err = planReply(nil, facts, message, nil, ask)
	if err != nil || plan.candidate.PlaybookHash != "" || len(plan.candidate.RuleIDs) != 0 {
		t.Fatalf("no playbook: %+v %v", plan.candidate, err)
	}
	// The audit keeps only well-formed trace values.
	if traceHash("nothex") != "" || traceHash(content.Hash()) != content.Hash() {
		t.Fatal("hash check")
	}
	if got := traceRuleIDs([]string{"ok", "ok", "Bad ID", "r_2", "x'; drop"}); len(got) != 2 || got[0] != "ok" || got[1] != "r_2" {
		t.Fatalf("rule ids: %v", got)
	}
}

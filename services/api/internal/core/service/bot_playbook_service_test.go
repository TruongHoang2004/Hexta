package service

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// fakePlaybookStore is an in-memory BotPlaybookStore for one tenant; writes honor the repository's predicates.
type fakePlaybookStore struct {
	scopes    map[string]types.MessagingScope // actor
	brains    map[string]string               // bot -> brain
	playbooks map[string]types.Playbook       // bot -> pointer row (Active/Draft ignored)
	versions  map[string]types.PlaybookVersion
	active    map[string]string // bot -> published version (the pointer row's active_version_id)
	grants    map[string]bool   // user -> bot configure grant
	audits    []string
}

func newFakePlaybookStore() *fakePlaybookStore {
	return &fakePlaybookStore{scopes: map[string]types.MessagingScope{}, brains: map[string]string{},
		playbooks: map[string]types.Playbook{}, versions: map[string]types.PlaybookVersion{}, active: map[string]string{}, grants: map[string]bool{}}
}

func (f *fakePlaybookStore) WithinBotPlaybooks(_ context.Context, fn func(repository.BotPlaybookStore) *apperrors.Error) *apperrors.Error {
	return fn(f)
}
func (f *fakePlaybookStore) Scope(_ context.Context, _, actor string) (types.MessagingScope, *apperrors.Error) {
	return f.scopes[actor], nil
}
func (f *fakePlaybookStore) MissingScripts(context.Context, string, []string) ([]string, *apperrors.Error) {
	return nil, nil
}
func (f *fakePlaybookStore) BotBrain(ctx context.Context, _, bot string) (string, *apperrors.Error) {
	brain, ok := f.brains[bot]
	if !ok {
		return "", apperrors.ErrNotFound(ctx, "bot", "not found")
	}
	return brain, nil
}
func (f *fakePlaybookStore) Playbook(_ context.Context, tenant, bot string, _ bool) (types.Playbook, *apperrors.Error) {
	row, ok := f.playbooks[bot]
	if !ok {
		return types.Playbook{TenantID: tenant, BotID: bot}, nil
	}
	row.Active, row.Draft = nil, nil
	for _, version := range f.versions {
		version := version
		switch {
		case version.BotID != bot:
		case version.PublishedAt == nil:
			row.Draft = &version
		case f.active[bot] == version.ID:
			row.Active = &version
		}
	}
	return row, nil
}

func (f *fakePlaybookStore) SavePlaybook(ctx context.Context, value types.Playbook, create bool) *apperrors.Error {
	current, exists := f.playbooks[value.BotID]
	if create == exists || (exists && current.Version != value.Version-1) {
		return apperrors.ErrConflict(ctx, "bot playbook", "changed; refresh before retrying")
	}
	if value.Active != nil {
		f.active[value.BotID] = value.Active.ID
	}
	f.playbooks[value.BotID] = value
	return nil
}
func (f *fakePlaybookStore) Version(ctx context.Context, _, bot, id string) (*types.PlaybookVersion, *apperrors.Error) {
	version, ok := f.versions[id]
	if !ok || version.BotID != bot {
		return nil, apperrors.ErrNotFound(ctx, "playbook version", "not found")
	}
	return &version, nil
}
func (f *fakePlaybookStore) NextVersionNumber(_ context.Context, _, bot string) (int64, *apperrors.Error) {
	var highest int64
	for _, version := range f.versions {
		if version.BotID == bot && version.Number > highest {
			highest = version.Number
		}
	}
	return highest + 1, nil
}
func (f *fakePlaybookStore) InsertVersion(_ context.Context, value types.PlaybookVersion) *apperrors.Error {
	f.versions[value.ID] = value
	return nil
}
func (f *fakePlaybookStore) SaveDraft(ctx context.Context, value types.PlaybookVersion) *apperrors.Error {
	if current, ok := f.versions[value.ID]; !ok || current.PublishedAt != nil {
		return apperrors.ErrConflict(ctx, "bot playbook", "changed")
	}
	f.versions[value.ID] = value
	return nil
}
func (f *fakePlaybookStore) PublishVersion(ctx context.Context, value types.PlaybookVersion) *apperrors.Error {
	return f.SaveDraft(ctx, value)
}
func (f *fakePlaybookStore) Audit(_ context.Context, _, _, action, _, _ string, _ any) *apperrors.Error {
	f.audits = append(f.audits, action)
	return nil
}
func (f *fakePlaybookStore) TestCases(context.Context, string, string) ([]types.BotTestCase, *apperrors.Error) {
	return nil, nil
}
func (f *fakePlaybookStore) TestCase(ctx context.Context, _, _, _ string) (*types.BotTestCase, *apperrors.Error) {
	return nil, apperrors.ErrNotFound(ctx, "test case", "not found")
}
func (f *fakePlaybookStore) InsertTestCase(context.Context, types.BotTestCase) *apperrors.Error {
	return nil
}
func (f *fakePlaybookStore) UpdateTestCase(context.Context, types.BotTestCase) *apperrors.Error {
	return nil
}
func (f *fakePlaybookStore) DeleteTestCase(context.Context, string, string, string, int64) *apperrors.Error {
	return nil
}
func (f *fakePlaybookStore) RecordTests(context.Context, string, string, string, bool, time.Time) *apperrors.Error {
	return nil
}
func (f *fakePlaybookStore) CanConfigureBots(_ context.Context, _, user string) (bool, *apperrors.Error) {
	return f.grants[user], nil
}
func (f *fakePlaybookStore) ConfigureGrants(context.Context, string) ([]types.BotConfigureGrant, *apperrors.Error) {
	return nil, nil
}
func (f *fakePlaybookStore) SetConfigureGrant(_ context.Context, _, user, _ string, granted bool, _ time.Time) *apperrors.Error {
	f.grants[user] = granted
	return nil
}
func (f *fakePlaybookStore) MemberIsActive(_ context.Context, _, user string) (bool, *apperrors.Error) {
	_, ok := f.scopes[user]
	return ok, nil
}
func (f *fakePlaybookStore) AutoSendsAI(context.Context, string, string) (bool, *apperrors.Error) {
	return false, nil
}
func (f *fakePlaybookStore) PublishedPlaybook(context.Context, string, string) (*types.PlaybookContent, *apperrors.Error) {
	return nil, nil
}

func playbookDraft(selfPronoun string) types.PlaybookContent {
	return types.PlaybookContent{SchemaVersion: types.PlaybookSchemaVersion, Persona: types.PlaybookPersona{SelfPronoun: selfPronoun, Tone: "friendly"}}
}

func TestBotPlaybookRulesWithoutDatabase(t *testing.T) {
	ctx := context.Background()
	tenant, bot, scriptBot := uuid.NewString(), uuid.NewString(), uuid.NewString()
	store := newFakePlaybookStore()
	store.scopes["owner"] = types.MessagingScope{Active: true, Member: true, Owner: true}
	store.scopes["sale"] = types.MessagingScope{Active: true, Member: true}
	store.brains[bot], store.brains[scriptBot] = types.BotKindAI, types.BotKindScript
	svc := NewBotPlaybookService(store)
	at := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return at }

	t.Run("authorization and bot kind", func(t *testing.T) {
		_, err := svc.Get(ctx, tenant, "", bot)
		requireSalesStatus(t, err, http.StatusUnauthorized)
		_, err = svc.Get(ctx, tenant, "stranger", bot)
		requireSalesStatus(t, err, http.StatusForbidden)
		_, err = svc.Get(ctx, tenant, "owner", "not-a-uuid")
		requireSalesStatus(t, err, http.StatusBadRequest)
		_, err = svc.Get(ctx, tenant, "owner", uuid.NewString())
		requireSalesStatus(t, err, http.StatusNotFound)
		_, err = svc.Get(ctx, tenant, "owner", scriptBot)
		requireSalesStatus(t, err, http.StatusBadRequest)
		_, err = svc.SaveDraft(ctx, tenant, "sale", bot, types.PlaybookDraftInput{Content: playbookDraft("em")})
		requireSalesStatus(t, err, http.StatusForbidden)
		if value, err := svc.Get(ctx, tenant, "sale", bot); err != nil || value.Version != 0 || value.Active != nil || value.Draft != nil {
			t.Fatalf("a member reads the empty playbook: %+v %v", value, err)
		}
	})

	t.Run("invalid content", func(t *testing.T) {
		content := playbookDraft("em")
		content.Persona.Greeting = "Chào {name}"
		_, err := svc.SaveDraft(ctx, tenant, "owner", bot, types.PlaybookDraftInput{Content: content})
		requireSalesStatus(t, err, http.StatusBadRequest)
		_, err = svc.PublishDraft(ctx, tenant, "owner", bot, 0)
		requireSalesStatus(t, err, http.StatusBadRequest) // no draft yet
	})

	t.Run("draft, publish, restore", func(t *testing.T) {
		// The fake store has no rollback: drop the pointer row the failed publish above created (the repository's
		// transaction undoes it).
		delete(store.playbooks, bot)
		value, err := svc.SaveDraft(ctx, tenant, "owner", bot, types.PlaybookDraftInput{Content: playbookDraft(" em ")})
		if err != nil || value.Version != 1 || value.Draft == nil || value.Draft.Number != 1 || value.Draft.Content.Persona.SelfPronoun != "em" || value.Active != nil {
			t.Fatalf("first draft: %+v %v", value, err)
		}
		// A stale version conflicts; the same content again keeps the version.
		_, err = svc.SaveDraft(ctx, tenant, "owner", bot, types.PlaybookDraftInput{Content: playbookDraft("mình"), ExpectedVersion: 0})
		requireSalesStatus(t, err, http.StatusConflict)
		if same, err := svc.SaveDraft(ctx, tenant, "owner", bot, types.PlaybookDraftInput{Content: playbookDraft("em"), ExpectedVersion: 1}); err != nil || same.Version != 1 {
			t.Fatalf("unchanged draft keeps the version: %+v %v", same, err)
		}
		value, err = svc.SaveDraft(ctx, tenant, "owner", bot, types.PlaybookDraftInput{Content: playbookDraft("mình"), ExpectedVersion: 1})
		if err != nil || value.Version != 2 || value.Draft.Number != 1 || value.Draft.Content.Persona.SelfPronoun != "mình" {
			t.Fatalf("the draft is edited in place: %+v %v", value, err)
		}
		value, err = svc.PublishDraft(ctx, tenant, "owner", bot, 2)
		if err != nil || value.Version != 3 || value.Draft != nil || value.Active == nil || value.Active.PublishedBy != "owner" || !value.Active.PublishedAt.Equal(at) {
			t.Fatalf("publish: %+v %v", value, err)
		}
		first := value.Active.ID
		// The next draft gets the next number; the published version is untouched.
		value, err = svc.SaveDraft(ctx, tenant, "owner", bot, types.PlaybookDraftInput{Content: playbookDraft("shop"), ExpectedVersion: 3})
		if err != nil || value.Draft.Number != 2 || value.Active.Content.Persona.SelfPronoun != "mình" {
			t.Fatalf("second draft: %+v %v", value, err)
		}
		_, err = svc.RestoreVersion(ctx, tenant, "owner", bot, value.Draft.ID, 4)
		requireSalesStatus(t, err, http.StatusBadRequest) // only a published version
		value, err = svc.RestoreVersion(ctx, tenant, "owner", bot, first, 4)
		if err != nil || value.Version != 5 || value.Draft.Content.Persona.SelfPronoun != "mình" || value.Draft.Number != 2 {
			t.Fatalf("restore copies into the draft: %+v %v", value, err)
		}
		want := []string{"bot_playbook.draft_saved", "bot_playbook.draft_saved", "bot_playbook.published", "bot_playbook.draft_saved", "bot_playbook.draft_saved"}
		if !slices.Equal(store.audits, want) {
			t.Fatalf("audits: %v", store.audits)
		}
	})
}

// The largest playbook the API accepts reaches the AI whole: its rendered guidance fits the run's constraint budget.
func TestLargestPlaybookFitsTheAIConstraintBudget(t *testing.T) {
	item := func(n int) string { return strings.TrimSpace(strings.Repeat("ạ ", n/2)) }
	list := make([]string, types.PlaybookListMaxItems)
	for i := range list {
		list[i] = item(types.PlaybookListItemMaxRunes)
	}
	examples := make([]types.PlaybookExample, types.PlaybookExamplesMax)
	for i := range examples {
		examples[i] = types.PlaybookExample{Customer: item(types.PlaybookExampleCustomerRunes), Reply: item(types.PlaybookExampleReplyRunes)}
	}
	content, problem := types.PlaybookContent{SchemaVersion: types.PlaybookSchemaVersion, Persona: types.PlaybookPersona{
		SelfPronoun: item(types.PlaybookPronounMaxRunes), CustomerPronoun: item(types.PlaybookPronounMaxRunes), Tone: "friendly",
		Length: "detailed", Emoji: "free", Language: "vi", Greeting: item(types.PlaybookPhraseMaxRunes), Closing: item(types.PlaybookPhraseMaxRunes),
		Do: list, Dont: list, Instructions: item(types.PlaybookInstructionsMaxRunes), Examples: examples}}.Normalize()
	if problem != nil {
		t.Fatal(problem)
	}
	text := content.Instructions()
	chunks := instructionConstraints(text)
	// Every word arrives: chunks rejoin to the rendered text up to the whitespace at the cuts.
	if strings.Join(strings.Fields(strings.Join(chunks, " ")), " ") != strings.Join(strings.Fields(text), " ") {
		t.Fatalf("guidance was cut: %d chunks of %d allowed", len(chunks), replyAIConstraintLimit)
	}
}

type stubPlaybooks struct {
	content *types.PlaybookContent
	err     *apperrors.Error
	asked   []string
}

func (s *stubPlaybooks) BotPlaybook(_ context.Context, _, botAgent string) (*types.PlaybookContent, *apperrors.Error) {
	s.asked = append(s.asked, botAgent)
	return s.content, s.err
}

func TestAIRequestUsesTheBotPlaybook(t *testing.T) {
	ctx := context.Background()
	job := types.ReplyProposal{ID: "job", TenantID: "tenant", TurnID: "turn", BotAgentID: "bot-agent"}
	message := types.MessagingMessage{ID: "m1", Body: "còn hàng không"}
	router := NewReplyRouterService(noHistory{}, nil, stubInstructions{text: "Xưng tôi"}, &fakeAI{})

	content := playbookDraft("em")
	request, err := router.aiRequest(ctx, job, message, nil, replyStyle{playbook: &content})
	if err != nil || len(request.Constraints) != 1 || !strings.Contains(request.Constraints[0], `Refer to yourself as "em".`) || strings.Contains(request.Constraints[0], "Xưng tôi") {
		t.Fatalf("the bot's playbook replaces the tenant instructions: %q %v", request.Constraints, err)
	}
	// Instruct rules add guidance for this message only.
	request, _ = router.aiRequest(ctx, job, message, nil, replyStyle{playbook: &content, extra: []string{"Nhắc khách đơn trên 500k được freeship"}})
	if !strings.Contains(strings.Join(request.Constraints, "\n"), "For this message: Nhắc khách đơn trên 500k được freeship") {
		t.Fatalf("instruct guidance: %q", request.Constraints)
	}
	// No published playbook: the tenant AI instructions apply.
	if request, err := router.aiRequest(ctx, job, message, nil, replyStyle{}); err != nil || !slices.Equal(request.Constraints, []string{"Xưng tôi"}) {
		t.Fatalf("fallback: %q %v", request.Constraints, err)
	}
}

// End to end with the database: the owner publishes the default bot's playbook and the bot's next AI run carries it.
func TestPublishedPlaybookReachesTheBotsAIRun(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	ctx := context.Background()
	playbooks := NewBotPlaybookService(repository.NewBotPlaybookRepository(b.db))
	b.router.UsePlaybooks(playbooks)
	if _, err := b.instructions.Update(ctx, b.tenant, b.owner, types.AIInstructionsUpdate{Instructions: "Xưng tôi"}); err != nil {
		t.Fatal(err)
	}
	bot := scanID(t, b, `SELECT id FROM bots WHERE tenant_id = ? AND is_default`, b.tenant)

	// A draft alone changes nothing for customers.
	value, err := playbooks.SaveDraft(ctx, b.tenant, b.owner, bot, types.PlaybookDraftInput{Content: playbookDraft("em")})
	if err != nil {
		t.Fatal(err)
	}
	b.ai.run = types.AIRun{Route: "clarify", Text: "Dạ anh/chị cần mẫu nào ạ?"}
	b.customer(t, "c1", "alo shop")
	b.route(t)
	if len(b.ai.started) != 1 || !slices.Equal(b.ai.started[0].Constraints, []string{"Xưng tôi"}) {
		t.Fatalf("draft is not used: %+v", b.ai.started)
	}

	if _, err := playbooks.PublishDraft(ctx, b.tenant, b.owner, bot, value.Version); err != nil {
		t.Fatal(err)
	}
	b.customer(t, "c2", "alo shop")
	b.route(t)
	if len(b.ai.started) != 2 || !strings.Contains(strings.Join(b.ai.started[1].Constraints, "\n"), `Refer to yourself as "em".`) ||
		strings.Contains(strings.Join(b.ai.started[1].Constraints, "\n"), "Xưng tôi") {
		t.Fatalf("published playbook is used: %+v", b.ai.started)
	}

	// The repository reads back what was stored, and a member of another tenant cannot see it.
	read, err := playbooks.Get(ctx, b.tenant, b.sale, bot)
	if err != nil || read.Version != 2 || read.Active == nil || read.Draft != nil || read.Active.Content.Persona.SelfPronoun != "em" {
		t.Fatalf("read back: %+v %v", read, err)
	}
	_, err = playbooks.Get(ctx, b.other, b.owner, bot)
	requireSalesStatus(t, err, http.StatusNotFound)
}

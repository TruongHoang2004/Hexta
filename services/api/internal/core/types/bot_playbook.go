package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Bot playbook (tenant bot customization P1, design 2026-12-06): how one bot answers customers. P1 holds the persona
// and style only; rules, tools and knowledge scope are later schema versions. The playbook shapes the wording of the
// bot's AI-written replies: it never adds facts, changes prices or policies, or decides which replies are sent (the
// platform floor in the AI prompt and Go's send checks stay in force).

// PlaybookSchemaVersion is the only content schema P1 accepts.
const PlaybookSchemaVersion = 1

// Playbook limits, counted in characters (runes) after trimming.
const (
	PlaybookPronounMaxRunes      = 30
	PlaybookPhraseMaxRunes       = 300
	PlaybookListMaxItems         = 10
	PlaybookListItemMaxRunes     = 200
	PlaybookInstructionsMaxRunes = 4000
	PlaybookExamplesMax          = 8
	PlaybookExampleCustomerRunes = 300
	PlaybookExampleReplyRunes    = 600
	PlaybookRulesMax             = 20
	PlaybookRuleNameRunes        = 80
	PlaybookKeywordsMax          = 10
	PlaybookKeywordRunes         = 60
	PlaybookRuleTextRunes        = 500
)

// Persona enums; an empty value means "not set" (the AI keeps its default).
var (
	PlaybookTones     = []string{"friendly", "professional", "casual", "enthusiastic"}
	PlaybookLengths   = []string{"short", "medium", "detailed"}
	PlaybookEmojis    = []string{"none", "light", "free"}
	PlaybookLanguages = []string{"auto", "vi", "en"}
)

// PlaybookExample is one sample exchange: a customer message and the reply the shop would write.
type PlaybookExample struct {
	Customer string `json:"customer"`
	Reply    string `json:"reply"`
}

// PlaybookPersona is the bot's persona and style.
type PlaybookPersona struct {
	SelfPronoun     string            `json:"self_pronoun"`
	CustomerPronoun string            `json:"customer_pronoun"`
	Tone            string            `json:"tone"`
	Length          string            `json:"length"`
	Emoji           string            `json:"emoji"`
	Language        string            `json:"language"`
	Greeting        string            `json:"greeting"`
	Closing         string            `json:"closing"`
	Do              []string          `json:"do"`
	Dont            []string          `json:"dont"`
	Instructions    string            `json:"instructions"`
	Examples        []PlaybookExample `json:"examples"`
}

// PlaybookHours are the shop's opening hours for outside_hours rules: Days are ISO weekdays (1 Monday … 7 Sunday),
// Open and Close "HH:MM" in Timezone (an IANA name), Open before Close.
type PlaybookHours struct {
	Timezone string `json:"timezone"`
	Days     []int  `json:"days"`
	Open     string `json:"open"`
	Close    string `json:"close"`
}

// PlaybookRuleWhen is a rule's condition; every set field must hold (AND), and at least one must be set. Keywords
// match any whole phrase, diacritics-insensitive. Intents are known only after the bot's AI run (owner decision B1),
// so a rule with intents is checked on the AI's candidate.
type PlaybookRuleWhen struct {
	Keywords     []string `json:"keywords"`
	OutsideHours bool     `json:"outside_hours"`
	FirstMessage bool     `json:"first_message"`
	HasMedia     bool     `json:"has_media"`
	Intents      []string `json:"intents"`
}

// Rule actions. reply_script answers with an active script (Go sends that script's stored text, never playbook
// text); handoff hands the conversation to staff; instruct adds guidance to the AI for this message; require_review
// makes the bot's reply wait for staff review.
const (
	RuleActionReplyScript   = "reply_script"
	RuleActionHandoff       = "handoff"
	RuleActionInstruct      = "instruct"
	RuleActionRequireReview = "require_review"
)

// PlaybookRuleActions lists the rule actions.
var PlaybookRuleActions = []string{RuleActionReplyScript, RuleActionHandoff, RuleActionInstruct, RuleActionRequireReview}

// PlaybookRuleThen is a rule's action.
type PlaybookRuleThen struct {
	Action   string `json:"action"`
	ScriptID string `json:"script_id"`
	Text     string `json:"text"`
}

// PlaybookRule is one "when … then …" rule. Rules are checked in order.
type PlaybookRule struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Enabled bool             `json:"enabled"`
	When    PlaybookRuleWhen `json:"when"`
	Then    PlaybookRuleThen `json:"then"`
}

// PlaybookContent is one playbook version's content.
type PlaybookContent struct {
	SchemaVersion int             `json:"schema_version"`
	Persona       PlaybookPersona `json:"persona"`
	// Hours is required by outside_hours rules; nil when not set.
	Hours *PlaybookHours `json:"hours"`
	Rules []PlaybookRule `json:"rules"`
	// DisabledTools are the live read-only tools (BotToolNames) this bot may not use; empty means all of them
	// (tenant bot customization P4). Go refuses a call to a disabled tool.
	DisabledTools []string `json:"disabled_tools"`
	// KnowledgeTags limit the bot's knowledge to sources with one of these tags plus untagged (shared) sources;
	// empty means all knowledge (tenant bot customization P5, owner decision B5). Matched by KnowledgeTagKey.
	KnowledgeTags []string `json:"knowledge_tags"`
}

// PlaybookKnowledgeTagsMax bounds a playbook's knowledge tags.
const PlaybookKnowledgeTagsMax = 20

// KnowledgeTagKeys returns the playbook's knowledge tag keys; nil content (a bot without a playbook) has none.
func (c *PlaybookContent) KnowledgeTagKeys() []string {
	if c == nil {
		return []string{}
	}
	return KnowledgeTagKeys(c.KnowledgeTags)
}

// Live tool names (the AI service's tools.proto contract) a playbook can turn off.
const (
	BotToolSearchProducts = "search_products"
	BotToolGetStock       = "get_stock"
	BotToolOrderStatus    = "get_order_status"
)

// BotToolNames lists the live tools.
var BotToolNames = []string{BotToolSearchProducts, BotToolGetStock, BotToolOrderStatus}

// ToolDisabled reports whether the playbook turns the tool off. A nil playbook (a bot without one) disables nothing.
func (c *PlaybookContent) ToolDisabled(tool string) bool {
	return c != nil && contains(c.DisabledTools, tool)
}

// PlaybookVersion is a stored playbook version; PublishedAt is nil for the draft.
type PlaybookVersion struct {
	ID, TenantID, BotID string
	Number              int64
	Content             PlaybookContent
	ContentHash         string
	CreatedBy           string
	UpdatedBy           string
	CreatedAt           time.Time
	UpdatedAt           time.Time
	PublishedAt         *time.Time
	PublishedBy         string
}

// Playbook is a bot's playbook: the published version, the draft (both optional) and the optimistic version that
// every change advances (0 before the first change).
type Playbook struct {
	TenantID, BotID string
	Version         int64
	Active, Draft   *PlaybookVersion
	UpdatedBy       string
	UpdatedAt       time.Time
	// TestsContentHash is the content hash that last passed every test case of the bot (owner decision B7), and
	// TestsPassedAt when; empty/nil when none did.
	TestsContentHash string
	TestsPassedAt    *time.Time
}

// PlaybookDraftInput replaces the bot's draft; ExpectedVersion is the playbook version last read.
type PlaybookDraftInput struct {
	Content         PlaybookContent
	ExpectedVersion int64
}

// PlaybookPreset is a ready-made starting playbook (data, not code).
type PlaybookPreset struct {
	ID, Name, Description string
	Content               PlaybookContent
}

// PlaybookProblem is a validation failure: the field path and a message safe to show.
type PlaybookProblem struct{ Field, Message string }

func (p *PlaybookProblem) Error() string { return p.Field + ": " + p.Message }

// Normalize trims every text, drops empty list items and returns the first problem, if any. The normalized content
// is what is stored and hashed.
func (c PlaybookContent) Normalize() (PlaybookContent, *PlaybookProblem) {
	if c.SchemaVersion != PlaybookSchemaVersion {
		return c, &PlaybookProblem{"schema_version", fmt.Sprintf("must be %d", PlaybookSchemaVersion)}
	}
	p := c.Persona
	var problem *PlaybookProblem
	text := func(field string, value string, max int) string {
		value = strings.TrimSpace(value)
		if problem == nil {
			problem = playbookText(field, value, max)
		}
		return value
	}
	choice := func(field, value string, allowed []string) string {
		value = strings.TrimSpace(value)
		if value != "" && problem == nil && !contains(allowed, value) {
			problem = &PlaybookProblem{field, "must be one of " + strings.Join(allowed, ", ")}
		}
		return value
	}
	list := func(field string, values []string) []string {
		result := []string{}
		for _, value := range values {
			if value = text(field, value, PlaybookListItemMaxRunes); value != "" {
				result = append(result, value)
			}
		}
		if len(result) > PlaybookListMaxItems && problem == nil {
			problem = &PlaybookProblem{field, fmt.Sprintf("must have at most %d items", PlaybookListMaxItems)}
		}
		return result
	}
	out := PlaybookPersona{
		SelfPronoun:     text("persona.self_pronoun", p.SelfPronoun, PlaybookPronounMaxRunes),
		CustomerPronoun: text("persona.customer_pronoun", p.CustomerPronoun, PlaybookPronounMaxRunes),
		Tone:            choice("persona.tone", p.Tone, PlaybookTones),
		Length:          choice("persona.length", p.Length, PlaybookLengths),
		Emoji:           choice("persona.emoji", p.Emoji, PlaybookEmojis),
		Language:        choice("persona.language", p.Language, PlaybookLanguages),
		Greeting:        text("persona.greeting", p.Greeting, PlaybookPhraseMaxRunes),
		Closing:         text("persona.closing", p.Closing, PlaybookPhraseMaxRunes),
		Do:              list("persona.do", p.Do),
		Dont:            list("persona.dont", p.Dont),
		Instructions:    text("persona.instructions", p.Instructions, PlaybookInstructionsMaxRunes),
		Examples:        []PlaybookExample{},
	}
	for _, example := range p.Examples {
		customer := text("persona.examples.customer", example.Customer, PlaybookExampleCustomerRunes)
		reply := text("persona.examples.reply", example.Reply, PlaybookExampleReplyRunes)
		if customer == "" && reply == "" {
			continue
		}
		if (customer == "" || reply == "") && problem == nil {
			problem = &PlaybookProblem{"persona.examples", "each example needs both a customer message and a reply"}
		}
		out.Examples = append(out.Examples, PlaybookExample{Customer: customer, Reply: reply})
	}
	if len(out.Examples) > PlaybookExamplesMax && problem == nil {
		problem = &PlaybookProblem{"persona.examples", fmt.Sprintf("must have at most %d examples", PlaybookExamplesMax)}
	}
	result := PlaybookContent{SchemaVersion: PlaybookSchemaVersion, Persona: out, Rules: []PlaybookRule{}, DisabledTools: []string{}}
	for _, tool := range c.DisabledTools {
		tool = strings.TrimSpace(tool)
		switch {
		case !contains(BotToolNames, tool):
			if problem == nil {
				problem = &PlaybookProblem{"disabled_tools", "must be one of " + strings.Join(BotToolNames, ", ")}
			}
		case !contains(result.DisabledTools, tool):
			result.DisabledTools = append(result.DisabledTools, tool)
		}
	}
	sort.Strings(result.DisabledTools)
	tags, ok := NormalizeKnowledgeTags(c.KnowledgeTags, PlaybookKnowledgeTagsMax)
	if !ok && problem == nil {
		problem = &PlaybookProblem{"knowledge_tags", fmt.Sprintf("must have at most %d tags of at most %d characters", PlaybookKnowledgeTagsMax, KnowledgeTagMaxLength)}
	}
	if tags == nil {
		tags = []string{}
	}
	result.KnowledgeTags = tags
	if c.Hours != nil {
		hours, hoursProblem := normalizeHours(*c.Hours)
		result.Hours = &hours
		if problem == nil {
			problem = hoursProblem
		}
	}
	rules, rulesProblem := normalizeRules(c.Rules, result.Hours != nil, text)
	result.Rules = rules
	if problem == nil {
		problem = rulesProblem
	}
	return result, problem
}

var playbookClock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
var playbookRuleID = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

func normalizeHours(h PlaybookHours) (PlaybookHours, *PlaybookProblem) {
	h.Timezone, h.Open, h.Close = strings.TrimSpace(h.Timezone), strings.TrimSpace(h.Open), strings.TrimSpace(h.Close)
	days := []int{}
	seen := map[int]bool{}
	for _, day := range h.Days {
		if day < 1 || day > 7 {
			return h, &PlaybookProblem{"hours.days", "must be weekdays 1 (Monday) to 7 (Sunday)"}
		}
		if !seen[day] {
			seen[day] = true
			days = append(days, day)
		}
	}
	sort.Ints(days)
	h.Days = days
	if _, err := time.LoadLocation(h.Timezone); err != nil || h.Timezone == "" || h.Timezone == "Local" {
		return h, &PlaybookProblem{"hours.timezone", "must be an IANA time zone such as Asia/Ho_Chi_Minh"}
	}
	if !playbookClock.MatchString(h.Open) || !playbookClock.MatchString(h.Close) || h.Open >= h.Close {
		return h, &PlaybookProblem{"hours", "open and close must be HH:MM with open before close"}
	}
	if len(days) == 0 {
		return h, &PlaybookProblem{"hours.days", "must name at least one day"}
	}
	return h, nil
}

// normalizeRules trims and checks rules; a rule without an ID gets rule_<n>. text is Normalize's text checker.
func normalizeRules(rules []PlaybookRule, hasHours bool, text func(string, string, int) string) ([]PlaybookRule, *PlaybookProblem) {
	result := []PlaybookRule{}
	var problem *PlaybookProblem
	fail := func(field, message string) {
		if problem == nil {
			problem = &PlaybookProblem{field, message}
		}
	}
	if len(rules) > PlaybookRulesMax {
		fail("rules", fmt.Sprintf("must have at most %d rules", PlaybookRulesMax))
	}
	ids := map[string]bool{}
	for i, rule := range rules {
		field := fmt.Sprintf("rules[%d]", i)
		rule.ID = strings.TrimSpace(rule.ID)
		if rule.ID == "" {
			for n := i + 1; ; n++ {
				if candidate := fmt.Sprintf("rule_%d", n); !ids[candidate] {
					rule.ID = candidate
					break
				}
			}
		}
		if !playbookRuleID.MatchString(rule.ID) || ids[rule.ID] {
			fail(field+".id", "must be unique: lowercase letters, digits, _ or -, at most 32")
		}
		ids[rule.ID] = true
		rule.Name = text(field+".name", rule.Name, PlaybookRuleNameRunes)
		keywords := []string{}
		for _, keyword := range rule.When.Keywords {
			if keyword = text(field+".when.keywords", keyword, PlaybookKeywordRunes); keyword != "" {
				keywords = append(keywords, keyword)
			}
		}
		if len(keywords) > PlaybookKeywordsMax {
			fail(field+".when.keywords", fmt.Sprintf("must have at most %d keywords", PlaybookKeywordsMax))
		}
		rule.When.Keywords = keywords
		intents := []string{}
		for _, intent := range rule.When.Intents {
			if ValidCustomerIntent(intent) == "" {
				fail(field+".when.intents", "must be purchase, after_sales or information")
			} else if !contains(intents, intent) {
				intents = append(intents, intent)
			}
		}
		rule.When.Intents = intents
		w := rule.When
		if len(w.Keywords) == 0 && !w.OutsideHours && !w.FirstMessage && !w.HasMedia && len(w.Intents) == 0 {
			fail(field+".when", "needs at least one condition")
		}
		if w.OutsideHours && !hasHours {
			fail(field+".when.outside_hours", "needs the shop's opening hours")
		}
		rule.Then.Action = strings.TrimSpace(rule.Then.Action)
		rule.Then.ScriptID = strings.TrimSpace(rule.Then.ScriptID)
		rule.Then.Text = text(field+".then.text", rule.Then.Text, PlaybookRuleTextRunes)
		switch rule.Then.Action {
		case RuleActionReplyScript:
			if _, err := uuid.Parse(rule.Then.ScriptID); err != nil {
				fail(field+".then.script_id", "must name a script")
			}
			rule.Then.Text = ""
		case RuleActionInstruct:
			if rule.Then.Text == "" {
				fail(field+".then.text", "is required for instruct")
			}
			if len(w.Intents) > 0 {
				// The intent is known only after the AI has answered, too late to instruct it.
				fail(field+".when.intents", "cannot be combined with instruct")
			}
			rule.Then.ScriptID = ""
		case RuleActionHandoff, RuleActionRequireReview:
			rule.Then.ScriptID, rule.Then.Text = "", ""
		default:
			fail(field+".then.action", "must be one of "+strings.Join(PlaybookRuleActions, ", "))
		}
		result = append(result, rule)
	}
	return result, problem
}

// ScriptIDs lists the scripts the playbook's reply_script rules name.
func (c PlaybookContent) ScriptIDs() []string {
	var ids []string
	for _, rule := range c.Rules {
		if rule.Then.Action == RuleActionReplyScript && !contains(ids, rule.Then.ScriptID) {
			ids = append(ids, rule.Then.ScriptID)
		}
	}
	return ids
}

// playbookText enforces a text field's limits: valid UTF-8, no control characters other than newline and tab, and
// no curly braces (shop text never looks like a template variable, as with the tenant AI instructions).
func playbookText(field, value string, max int) *PlaybookProblem {
	if !utf8.ValidString(value) {
		return &PlaybookProblem{field, "must be valid UTF-8 text"}
	}
	if utf8.RuneCountInString(value) > max {
		return &PlaybookProblem{field, fmt.Sprintf("must be at most %d characters", max)}
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return &PlaybookProblem{field, "must not contain control characters other than newline and tab"}
		}
		if r == '{' || r == '}' {
			return &PlaybookProblem{field, "must not contain curly braces"}
		}
	}
	return nil
}

func contains(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}

// Hash is the SHA-256 of the content's canonical JSON (normalized content marshals deterministically).
func (c PlaybookContent) Hash() string {
	encoded, _ := json.Marshal(c)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

var playbookToneText = map[string]string{
	"friendly":     "friendly and warm",
	"professional": "professional and polite",
	"casual":       "casual and relaxed, like chatting with a friend",
	"enthusiastic": "enthusiastic and energetic",
}

var playbookLengthText = map[string]string{
	"short":    "short: one to three sentences",
	"medium":   "medium: a few sentences",
	"detailed": "detailed when the question needs it",
}

var playbookEmojiText = map[string]string{
	"none":  "Do not use emoji.",
	"light": "Use at most one or two emoji in a reply.",
	"free":  "Emoji are welcome where they fit.",
}

var playbookLanguageText = map[string]string{
	"vi": "Reply in Vietnamese.",
	"en": "Reply in English.",
}

// Instructions renders the persona as the shop's style guidance for the AI (one line per setting, examples last).
// Empty settings are left out, so an empty playbook renders nothing and the AI keeps its defaults.
func (c PlaybookContent) Instructions() string {
	p := c.Persona
	var lines []string
	add := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	if p.SelfPronoun != "" {
		add("Refer to yourself as \"%s\".", p.SelfPronoun)
	}
	if p.CustomerPronoun != "" {
		add("Address the customer as \"%s\".", p.CustomerPronoun)
	}
	if text := playbookToneText[p.Tone]; text != "" {
		add("Tone: %s.", text)
	}
	if text := playbookLengthText[p.Length]; text != "" {
		add("Reply length: %s.", text)
	}
	if text := playbookEmojiText[p.Emoji]; text != "" {
		lines = append(lines, text)
	}
	if text := playbookLanguageText[p.Language]; text != "" {
		lines = append(lines, text)
	}
	if p.Greeting != "" {
		add("When greeting a customer for the first time in a conversation, use: %s", oneLine(p.Greeting))
	}
	if p.Closing != "" {
		add("When the conversation is wrapping up, close with: %s", oneLine(p.Closing))
	}
	for _, item := range p.Do {
		add("Do: %s", oneLine(item))
	}
	for _, item := range p.Dont {
		add("Don't: %s", oneLine(item))
	}
	if p.Instructions != "" {
		lines = append(lines, "Shop's own guidance:", p.Instructions)
	}
	if len(p.Examples) > 0 {
		lines = append(lines, "Example replies in the shop's style (copy the style, never the facts):")
		for _, example := range p.Examples {
			add("Customer: %s\nShop: %s", oneLine(example.Customer), oneLine(example.Reply))
		}
	}
	return strings.Join(lines, "\n")
}

func oneLine(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// PlaybookPresets are Hexta's starting playbooks. The shop copies one into its draft and edits it.
var PlaybookPresets = []PlaybookPreset{
	{ID: "friendly-fashion", Name: "Thời trang – thân thiện", Description: "Xưng em, gọi anh/chị, giọng vui vẻ, câu ngắn, ít emoji.",
		Content: PlaybookContent{SchemaVersion: PlaybookSchemaVersion, Persona: PlaybookPersona{
			SelfPronoun: "em", CustomerPronoun: "anh/chị", Tone: "friendly", Length: "short", Emoji: "light", Language: "vi",
			Greeting: "Dạ em chào anh/chị ạ!", Closing: "Anh/chị cần thêm gì cứ nhắn em nhé ạ!",
			Do:       []string{"Gợi ý size theo chiều cao, cân nặng khi khách hỏi size", "Kết thúc câu bằng \"ạ\" cho lịch sự"},
			Dont:     []string{"Không hối thúc khách chốt đơn"},
			Examples: []PlaybookExample{{Customer: "áo này còn size M ko shop", Reply: "Dạ mẫu này size M vẫn còn ạ. Anh/chị cao và nặng bao nhiêu để em tư vấn size chuẩn hơn nhé ạ!"}}}}},
	{ID: "professional-cosmetics", Name: "Mỹ phẩm – chuyên nghiệp", Description: "Xưng shop, gọi bạn, giọng chuyên nghiệp, trả lời đầy đủ, không emoji.",
		Content: PlaybookContent{SchemaVersion: PlaybookSchemaVersion, Persona: PlaybookPersona{
			SelfPronoun: "shop", CustomerPronoun: "bạn", Tone: "professional", Length: "medium", Emoji: "none", Language: "vi",
			Greeting: "Chào bạn, shop có thể hỗ trợ gì cho bạn ạ?",
			Do:       []string{"Hỏi loại da của khách trước khi gợi ý sản phẩm", "Nhắc khách thử sản phẩm ở vùng da nhỏ trước khi dùng"},
			Dont:     []string{"Không khẳng định sản phẩm chữa được bệnh da liễu"}}}},
	{ID: "concise-electronics", Name: "Đồ điện tử – ngắn gọn", Description: "Xưng mình, gọi bạn, trả lời thẳng vào thông số, không emoji.",
		Content: PlaybookContent{SchemaVersion: PlaybookSchemaVersion, Persona: PlaybookPersona{
			SelfPronoun: "mình", CustomerPronoun: "bạn", Tone: "casual", Length: "short", Emoji: "none", Language: "vi",
			Do:   []string{"Nêu thông số và thời gian bảo hành khi có trong dữ liệu"},
			Dont: []string{"Không so sánh chê sản phẩm của hãng khác"}}}},
}

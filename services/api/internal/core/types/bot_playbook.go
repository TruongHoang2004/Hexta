package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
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

// PlaybookContent is one playbook version's content.
type PlaybookContent struct {
	SchemaVersion int             `json:"schema_version"`
	Persona       PlaybookPersona `json:"persona"`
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
	return PlaybookContent{SchemaVersion: PlaybookSchemaVersion, Persona: out}, problem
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

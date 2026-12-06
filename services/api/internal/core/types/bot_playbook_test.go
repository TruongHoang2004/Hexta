package types

import (
	"strings"
	"testing"
)

func validPlaybook() PlaybookContent {
	return PlaybookContent{SchemaVersion: PlaybookSchemaVersion, Persona: PlaybookPersona{
		SelfPronoun: "  em ", CustomerPronoun: "anh/chị", Tone: "friendly", Length: "short", Emoji: "light", Language: "vi",
		Greeting: "Dạ em chào anh/chị ạ!", Do: []string{" Gợi ý size ", "", "  "}, Dont: nil,
		Instructions: "Luôn cảm ơn khách.\n\tKhông hối thúc.",
		Examples:     []PlaybookExample{{Customer: "còn size M ko", Reply: "Dạ còn ạ"}, {Customer: " ", Reply: ""}}}}
}

func TestPlaybookNormalize(t *testing.T) {
	got, problem := validPlaybook().Normalize()
	if problem != nil {
		t.Fatal(problem)
	}
	p := got.Persona
	if p.SelfPronoun != "em" || len(p.Do) != 1 || p.Do[0] != "Gợi ý size" || p.Dont == nil || len(p.Dont) != 0 || len(p.Examples) != 1 {
		t.Fatalf("trimmed and empty items dropped: %+v", p)
	}
	again, _ := got.Normalize()
	if again.Hash() != got.Hash() || len(got.Hash()) != 64 {
		t.Fatal("normalized content hashes stably")
	}

	for name, mutate := range map[string]func(*PlaybookContent){
		"schema version":   func(c *PlaybookContent) { c.SchemaVersion = 2 },
		"tone enum":        func(c *PlaybookContent) { c.Persona.Tone = "rude" },
		"language enum":    func(c *PlaybookContent) { c.Persona.Language = "fr" },
		"curly braces":     func(c *PlaybookContent) { c.Persona.Greeting = "Chào {customer_name}" },
		"control char":     func(c *PlaybookContent) { c.Persona.Instructions = "a\x00b" },
		"pronoun too long": func(c *PlaybookContent) { c.Persona.SelfPronoun = strings.Repeat("e", PlaybookPronounMaxRunes+1) },
		"instructions": func(c *PlaybookContent) {
			c.Persona.Instructions = strings.Repeat("ữ", PlaybookInstructionsMaxRunes+1)
		},
		"too many do": func(c *PlaybookContent) {
			c.Persona.Do = strings.Split(strings.Repeat("x,", PlaybookListMaxItems+1), ",")
		},
		"half example": func(c *PlaybookContent) { c.Persona.Examples = []PlaybookExample{{Customer: "hi"}} },
		"too many examples": func(c *PlaybookContent) {
			c.Persona.Examples = make([]PlaybookExample, PlaybookExamplesMax+1)
			for i := range c.Persona.Examples {
				c.Persona.Examples[i] = PlaybookExample{Customer: "a", Reply: "b"}
			}
		},
	} {
		content := validPlaybook()
		mutate(&content)
		if _, problem := content.Normalize(); problem == nil {
			t.Errorf("%s: expected a problem", name)
		}
	}
	// Exactly at the limits is accepted (characters, not bytes).
	content := validPlaybook()
	content.Persona.Instructions = strings.Repeat("ữ", PlaybookInstructionsMaxRunes)
	if _, problem := content.Normalize(); problem != nil {
		t.Fatal(problem)
	}
}

func TestPlaybookInstructions(t *testing.T) {
	if text := (PlaybookContent{SchemaVersion: 1}).Instructions(); text != "" {
		t.Fatalf("an empty playbook renders nothing: %q", text)
	}
	content, _ := validPlaybook().Normalize()
	text := content.Instructions()
	for _, want := range []string{`Refer to yourself as "em".`, `Address the customer as "anh/chị".`, "Tone: friendly and warm.",
		"Reply in Vietnamese.", "Do: Gợi ý size", "Shop's own guidance:\nLuôn cảm ơn khách.", "Customer: còn size M ko\nShop: Dạ còn ạ"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "{") {
		t.Fatal("rendered guidance never contains braces")
	}
}

func TestPlaybookPresetsAreValid(t *testing.T) {
	seen := map[string]bool{}
	for _, preset := range PlaybookPresets {
		normalized, problem := preset.Content.Normalize()
		if problem != nil || seen[preset.ID] || preset.Name == "" {
			t.Fatalf("preset %s: %v", preset.ID, problem)
		}
		seen[preset.ID] = true
		if normalized.Instructions() == "" {
			t.Fatalf("preset %s renders guidance", preset.ID)
		}
	}
}

// Package httpmap converts bot playbooks to HTTP DTOs and back.
package httpmap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
)

// Content maps request content to core content (validation happens in the service).
func Content(value dto.PlaybookContentDTO) types.PlaybookContent {
	p := value.Persona
	examples := make([]types.PlaybookExample, 0, len(p.Examples))
	for _, example := range p.Examples {
		examples = append(examples, types.PlaybookExample{Customer: example.Customer, Reply: example.Reply})
	}
	result := types.PlaybookContent{SchemaVersion: value.SchemaVersion, Persona: types.PlaybookPersona{
		SelfPronoun: p.SelfPronoun, CustomerPronoun: p.CustomerPronoun, Tone: p.Tone, Length: p.Length, Emoji: p.Emoji,
		Language: p.Language, Greeting: p.Greeting, Closing: p.Closing, Do: p.Do, Dont: p.Dont, Instructions: p.Instructions,
		Examples: examples}}
	if h := value.Hours; h != nil {
		result.Hours = &types.PlaybookHours{Timezone: h.Timezone, Days: h.Days, Open: h.Open, Close: h.Close}
	}
	for _, rule := range value.Rules {
		result.Rules = append(result.Rules, types.PlaybookRule{ID: rule.ID, Name: rule.Name, Enabled: rule.Enabled,
			When: types.PlaybookRuleWhen{Keywords: rule.When.Keywords, OutsideHours: rule.When.OutsideHours, FirstMessage: rule.When.FirstMessage,
				HasMedia: rule.When.HasMedia, Intents: rule.When.Intents},
			Then: types.PlaybookRuleThen{Action: rule.Then.Action, ScriptID: rule.Then.ScriptID, Text: rule.Then.Text}})
	}
	return result
}

// ContentDTO maps core content to its DTO; lists are never null.
func ContentDTO(value types.PlaybookContent) dto.PlaybookContentDTO {
	p := value.Persona
	examples := make([]dto.PlaybookExampleDTO, 0, len(p.Examples))
	for _, example := range p.Examples {
		examples = append(examples, dto.PlaybookExampleDTO{Customer: example.Customer, Reply: example.Reply})
	}
	list := func(values []string) []string {
		if values == nil {
			return []string{}
		}
		return values
	}
	result := dto.PlaybookContentDTO{SchemaVersion: value.SchemaVersion, Persona: dto.PlaybookPersonaDTO{
		SelfPronoun: p.SelfPronoun, CustomerPronoun: p.CustomerPronoun, Tone: p.Tone, Length: p.Length, Emoji: p.Emoji,
		Language: p.Language, Greeting: p.Greeting, Closing: p.Closing, Do: list(p.Do), Dont: list(p.Dont),
		Instructions: p.Instructions, Examples: examples}, Rules: []dto.PlaybookRuleDTO{}}
	if h := value.Hours; h != nil {
		days := h.Days
		if days == nil {
			days = []int{}
		}
		result.Hours = &dto.PlaybookHoursDTO{Timezone: h.Timezone, Days: days, Open: h.Open, Close: h.Close}
	}
	for _, rule := range value.Rules {
		result.Rules = append(result.Rules, dto.PlaybookRuleDTO{ID: rule.ID, Name: rule.Name, Enabled: rule.Enabled,
			When: dto.PlaybookRuleWhenDTO{Keywords: list(rule.When.Keywords), OutsideHours: rule.When.OutsideHours, FirstMessage: rule.When.FirstMessage,
				HasMedia: rule.When.HasMedia, Intents: list(rule.When.Intents)},
			Then: dto.PlaybookRuleThenDTO{Action: rule.Then.Action, ScriptID: rule.Then.ScriptID, Text: rule.Then.Text}})
	}
	return result
}

func version(value *types.PlaybookVersion) *dto.PlaybookVersionResponse {
	if value == nil {
		return nil
	}
	return &dto.PlaybookVersionResponse{ID: value.ID, Number: value.Number, Content: ContentDTO(value.Content),
		ContentHash: value.ContentHash, UpdatedAt: value.UpdatedAt, PublishedAt: value.PublishedAt}
}

// Playbook maps a bot's playbook; updated_at is null until the first change.
func Playbook(value types.Playbook) dto.BotPlaybookResponse {
	result := dto.BotPlaybookResponse{BotID: value.BotID, Version: value.Version, Active: version(value.Active), Draft: version(value.Draft)}
	switch {
	case value.Draft != nil:
		result.DraftPreview = value.Draft.Content.Instructions()
	case value.Active != nil:
		result.DraftPreview = value.Active.Content.Instructions()
	}
	if !value.UpdatedAt.IsZero() {
		updated := value.UpdatedAt
		result.UpdatedAt = &updated
	}
	return result
}

// Presets maps Hexta's starting playbooks.
func Presets(values []types.PlaybookPreset) []dto.PlaybookPresetResponse {
	result := make([]dto.PlaybookPresetResponse, 0, len(values))
	for _, value := range values {
		result = append(result, dto.PlaybookPresetResponse{ID: value.ID, Name: value.Name, Description: value.Description, Content: ContentDTO(value.Content)})
	}
	return result
}

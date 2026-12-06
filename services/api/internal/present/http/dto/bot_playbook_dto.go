package dto

import "time"

// PlaybookExampleDTO is one sample exchange in the shop's style.
type PlaybookExampleDTO struct {
	Customer string `json:"customer"`
	Reply    string `json:"reply"`
}

// PlaybookPersonaDTO is the bot's persona and style. Empty strings and lists mean "not set". Enums: tone
// friendly|professional|casual|enthusiastic, length short|medium|detailed, emoji none|light|free, language auto|vi|en.
type PlaybookPersonaDTO struct {
	SelfPronoun     string               `json:"self_pronoun"`
	CustomerPronoun string               `json:"customer_pronoun"`
	Tone            string               `json:"tone"`
	Length          string               `json:"length"`
	Emoji           string               `json:"emoji"`
	Language        string               `json:"language"`
	Greeting        string               `json:"greeting"`
	Closing         string               `json:"closing"`
	Do              []string             `json:"do"`
	Dont            []string             `json:"dont"`
	Instructions    string               `json:"instructions"`
	Examples        []PlaybookExampleDTO `json:"examples"`
}

// PlaybookContentDTO is a playbook version's content; schema_version must be 1.
type PlaybookContentDTO struct {
	SchemaVersion int                `json:"schema_version"`
	Persona       PlaybookPersonaDTO `json:"persona"`
}

// PlaybookVersionResponse is one playbook version; published_at is null for the draft.
type PlaybookVersionResponse struct {
	ID          string             `json:"id"`
	Number      int64              `json:"number"`
	Content     PlaybookContentDTO `json:"content"`
	ContentHash string             `json:"content_hash"`
	UpdatedAt   time.Time          `json:"updated_at"`
	PublishedAt *time.Time         `json:"published_at"`
}

// BotPlaybookResponse is a bot's playbook. version 0 means it was never changed. active is the published version the
// bot answers with (null: the tenant AI instructions apply); draft is the unpublished edit (null when none).
// draft_preview is how the draft (else the published version) is shown to the AI as the shop's style guidance.
type BotPlaybookResponse struct {
	BotID        string                   `json:"bot_id"`
	Version      int64                    `json:"version"`
	Active       *PlaybookVersionResponse `json:"active"`
	Draft        *PlaybookVersionResponse `json:"draft"`
	DraftPreview string                   `json:"draft_preview"`
	UpdatedAt    *time.Time               `json:"updated_at"`
}

// SavePlaybookDraftRequest replaces the bot's draft. expected_version is the playbook version last read.
type SavePlaybookDraftRequest struct {
	ExpectedVersion int64               `json:"expected_version" validate:"min=0"`
	Content         *PlaybookContentDTO `json:"content" validate:"required"`
}

// PlaybookVersionRequest carries the playbook version last read (publish, restore).
type PlaybookVersionRequest struct {
	ExpectedVersion int64 `json:"expected_version" validate:"min=0"`
}

// PlaybookPresetResponse is a ready-made starting playbook.
type PlaybookPresetResponse struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Content     PlaybookContentDTO `json:"content"`
}

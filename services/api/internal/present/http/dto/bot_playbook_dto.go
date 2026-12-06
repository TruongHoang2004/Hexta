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

// PlaybookHoursDTO are the shop's opening hours: days 1 (Monday) to 7 (Sunday), open/close HH:MM in an IANA timezone.
type PlaybookHoursDTO struct {
	Timezone string `json:"timezone"`
	Days     []int  `json:"days"`
	Open     string `json:"open"`
	Close    string `json:"close"`
}

// PlaybookRuleWhenDTO is a rule's condition (all set fields must hold). intents are checked on the AI's answer.
type PlaybookRuleWhenDTO struct {
	Keywords     []string `json:"keywords"`
	OutsideHours bool     `json:"outside_hours"`
	FirstMessage bool     `json:"first_message"`
	HasMedia     bool     `json:"has_media"`
	Intents      []string `json:"intents" enums:"purchase,after_sales,information"`
}

// PlaybookRuleThenDTO is a rule's action: reply_script (script_id), handoff, instruct (text) or require_review.
type PlaybookRuleThenDTO struct {
	Action   string `json:"action" enums:"reply_script,handoff,instruct,require_review"`
	ScriptID string `json:"script_id"`
	Text     string `json:"text"`
}

// PlaybookRuleDTO is one rule; an empty id is assigned rule_<n>.
type PlaybookRuleDTO struct {
	ID      string              `json:"id"`
	Name    string              `json:"name"`
	Enabled bool                `json:"enabled"`
	When    PlaybookRuleWhenDTO `json:"when"`
	Then    PlaybookRuleThenDTO `json:"then"`
}

// PlaybookContentDTO is a playbook version's content; schema_version must be 1. hours is null when not set; rules are
// checked in order (at most 20).
type PlaybookContentDTO struct {
	SchemaVersion int                `json:"schema_version"`
	Persona       PlaybookPersonaDTO `json:"persona"`
	Hours         *PlaybookHoursDTO  `json:"hours"`
	Rules         []PlaybookRuleDTO  `json:"rules"`
	// DisabledTools are live tools (search_products, get_stock, get_order_status) the bot may not use; empty: all.
	DisabledTools []string `json:"disabled_tools"`
	// KnowledgeTags (at most 20; see GET /knowledge-tags) limit the bot's knowledge to sources with one of these
	// tags plus untagged sources; empty: all knowledge. Product search is limited the same way.
	KnowledgeTags []string `json:"knowledge_tags"`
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
	// TestsContentHash is the content hash that last passed all of the bot's test cases (empty when none did);
	// compare with the content_hash of active or draft.
	TestsContentHash string     `json:"tests_content_hash"`
	TestsPassedAt    *time.Time `json:"tests_passed_at"`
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

// BotConfigureAccessResponse tells the caller what they may do with bot playbooks, the playground and test cases:
// owner is the tenant owner, can_configure is true for the owner and for a member the owner allowed.
type BotConfigureAccessResponse struct {
	CanConfigure bool `json:"can_configure"`
	Owner        bool `json:"owner"`
}

// BotConfigureGrantResponse is a member allowed to configure bots.
type BotConfigureGrantResponse struct {
	UserID    string    `json:"user_id"`
	GrantedBy string    `json:"granted_by"`
	CreatedAt time.Time `json:"created_at"`
}

// BotConfigureGrantsResponse lists the members allowed to configure bots (the owner is implicit).
type BotConfigureGrantsResponse struct {
	Items []BotConfigureGrantResponse `json:"items"`
}

// SetBotConfigureGrantRequest allows (true) or stops (false) a member from configuring bots.
type SetBotConfigureGrantRequest struct {
	Granted *bool `json:"granted" validate:"required"`
}

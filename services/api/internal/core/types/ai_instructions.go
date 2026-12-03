package types

import "time"

// AIInstructionsMaxRunes bounds the owner's AI instructions, counted in characters (runes) after trimming.
const AIInstructionsMaxRunes = 2000

// AIInstructions are the tenant owner's free-text instructions for the AI that drafts replies (tone, how to address
// customers, greetings and closings, emphasis). Version 0 with an empty text means the owner never saved any.
// UpdatedAt is zero until the first save.
type AIInstructions struct {
	TenantID, Instructions, UpdatedBy string
	Version                           int64
	UpdatedAt                         time.Time
}

// AIInstructionsUpdate replaces the instructions; ExpectedVersion is the version last read (0 before the first save).
type AIInstructionsUpdate struct {
	Instructions    string
	ExpectedVersion int64
}

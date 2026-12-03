package dto

import "time"

// AIInstructionsResponse is the tenant owner's instructions for the AI that drafts replies. version 0 with empty
// instructions and a null updated_at means the owner never saved any.
type AIInstructionsResponse struct {
	Instructions string     `json:"instructions"`
	Version      int64      `json:"version"`
	UpdatedAt    *time.Time `json:"updated_at"`
}

// UpdateAIInstructionsRequest replaces the instructions; an empty string clears them. expected_version is the version
// last read (0 before the first save). The service trims the text and enforces its limits (at most 2000 characters,
// no control characters other than newline and tab, no curly braces); the request body itself is size-bounded by the
// controller.
type UpdateAIInstructionsRequest struct {
	Instructions    *string `json:"instructions" validate:"required"`
	ExpectedVersion int64   `json:"expected_version" validate:"min=0"`
}

package types

import "time"

// Review example outcomes (owner decision 2026-12-04): how staff decided an AI answer or clarifying question.
const (
	ReviewOutcomeSent      = "sent"      // sent unedited
	ReviewOutcomeEdited    = "edited"    // edited, then sent
	ReviewOutcomeDiscarded = "discarded" // discarded; nothing sent
)

// Review example priorities, set by staff: high examples rank first for the answer model, low ones last.
const (
	ReviewPriorityLow    = 0
	ReviewPriorityNormal = 1
	ReviewPriorityHigh   = 2
)

// Review example bounds (the stored texts are already masked).
const (
	ReviewExampleMaxQuestion = 2000
	ReviewExampleMaxText     = 4000
)

// ReviewExample is one staff review of an AI answer, kept as guidance for the answer model. Question, AIText and
// FinalText are masked by Go before storage (customer name, order numbers, phones, emails). FinalText is empty for a
// discarded answer. Revision advances on every change; DeletedAt marks a tombstone removed from the AI knowledge.
type ReviewExample struct {
	ID, TenantID, ProposalID, Outcome string
	Question, AIText, FinalText       string
	ReviewedBy                        string
	Priority                          int
	Revision                          int64
	CreatedAt, UpdatedAt              time.Time
	DeletedAt                         *time.Time
	// SyncState and SyncError are the knowledge sync job state (list reads only; empty when no job exists).
	SyncState, SyncError string
}

// ReviewExampleQuery filters (outcome: empty for all) and sorts (newest or priority) the staff list.
type ReviewExampleQuery struct {
	Outcome, Sort string
	Page, Size    int
}

// ReviewExamplePage is one page of live review examples and whether the caller may change them.
type ReviewExamplePage struct {
	Items     []ReviewExample
	Total     int64
	CanManage bool
}

// ValidReviewOutcome reports whether value is a review outcome.
func ValidReviewOutcome(value string) bool {
	return value == ReviewOutcomeSent || value == ReviewOutcomeEdited || value == ReviewOutcomeDiscarded
}

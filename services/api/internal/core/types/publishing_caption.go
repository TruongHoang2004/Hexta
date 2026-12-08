package types

// CaptionRequest asks for suggested post text.
type CaptionRequest struct {
	Brief, Draft, Tone, Language string
}

// Caption is a suggestion a person reads before using. Simulated marks the offline stand-in.
type Caption struct {
	Text      string
	Simulated bool
}

const (
	CaptionMaxBrief = 2000
	CaptionMaxDraft = 4000
	CaptionMaxTone  = 100
)

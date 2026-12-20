package service

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

// IReplyAIClient is the internal AI run capability (Python AIService over gRPC). Every returned field is untrusted
// candidate data; Go applies all business gates.
type IReplyAIClient interface {
	StartRun(context.Context, types.AIRunRequest) (types.AIRun, error)
	GetRun(context.Context, string, string) (types.AIRun, error)
	CancelRun(context.Context, string, string) error
}

// ReplyScriptSource is the active script read the router uses (ScriptService.ActiveScriptVersions).
type ReplyScriptSource interface {
	ActiveScriptVersions(context.Context, string) ([]types.ActiveScriptVersion, *apperrors.Error)
}

// AIInstructionsSource is the tenant owner's AI instructions read the router uses
// (AIInstructionsService.TenantInstructions); an empty text means none.
type AIInstructionsSource interface {
	TenantInstructions(context.Context, string) (string, *apperrors.Error)
}

// BotPlaybookSource is the bot playbook read the router uses (BotPlaybookService.BotInstructions): the published
// playbook of the bot behind a bot agent rendered as style guidance; found is false when the bot has none.
type BotPlaybookSource interface {
	BotPlaybook(ctx context.Context, tenant, botAgent string) (*types.PlaybookContent, *apperrors.Error)
}

// replyStyle is what shapes an AI request beyond the conversation: the bot's published playbook (nil: the tenant AI
// instructions apply) and guidance from the playbook's instruct rules for this message.
type replyStyle struct {
	playbook *types.PlaybookContent
	extra    []string
}

const (
	// replyAIPollFirst is the first poll delay of an accepted AI run; it doubles up to replyAIPollDelay, so a fast run
	// is picked up within about a second instead of after a fixed 2 s.
	replyAIPollFirst = 250 * time.Millisecond
	// replyAIPollDelay is the steady delay between polls of an AI run still in progress.
	replyAIPollDelay = 2 * time.Second
	// replyAIMaxAttempts bounds polling (~80 s: 0.25+0.5+1 s, then 2 s) beyond the AI service's 65 s execution budget.
	replyAIMaxAttempts = 43
	// With the AI run completion callback (P8b) the AI service wakes the job when the run ends; the router only
	// polls sparsely as a fallback for a lost callback: every replyAICallbackFallback, at most replyAICallbackAttempts
	// times (90 s, beyond the 65 s execution budget).
	replyAICallbackFallback = 15 * time.Second
	replyAICallbackAttempts = 7
	// replySessionLimit and replySessionChars cap the session history sent to the AI service (the AI contract's
	// limits). Whole sessions normally fit; the newest messages are kept when one does not. The AI service keeps the
	// prompt bounded with a recent window and a cached rolling summary of the older messages.
	replySessionLimit = 400
	replySessionChars = 200000
	// replyAIScriptLimit is the AI contract's script snapshot cap.
	replyAIScriptLimit = 50
	// replyAIConstraintRunes and replyAIConstraintLimit are the AI contract's constraint limits (characters per
	// constraint, constraints per run); the owner's AI instructions are sent within them.
	replyAIConstraintRunes = 1000
	replyAIConstraintLimit = 20
	// replyTextLimit is the channel text limit; longer candidates are not proposed.
	replyTextLimit = 2000
)

// ReplyRouterService is the bot's decision logic (the former reply router, MVP 5 FR-5.2; since agent conversation P9b
// it has no loop and no job queue of its own: the bot worker drives it from the agent events and the bot send action
// applies its decision rules). For one customer message:
//
//  1. an active script whose trigger matches (MatchScript, deterministic) gives the script answer;
//  2. otherwise the AI service is asked for a candidate (StartRun, then the completion callback or a sparse GetRun);
//  3. a handoff (or an AI failure) moves the turn to WAITING_STAFF with a reason.
//
// decideJob turns a candidate into a pending proposal with its draft or, when every gate passes (autoSendEligible), an automatic send; fenced work is superseded.
type ReplyRouterService struct {
	store        repository.ReplyRouterStore
	scripts      ReplyScriptSource
	instructions AIInstructionsSource
	// playbooks is optional: without it (or for a decision without a bot agent) the tenant AI instructions apply.
	playbooks BotPlaybookSource
	ai        IReplyAIClient
	now       func() time.Time
	// callback is set when the AI service calls back on run completion (P8b): polling becomes a sparse fallback.
	callback bool
}

func NewReplyRouterService(store repository.ReplyRouterStore, scripts ReplyScriptSource, instructions AIInstructionsSource, ai IReplyAIClient) *ReplyRouterService {
	return &ReplyRouterService{store: store, scripts: scripts, instructions: instructions, ai: ai, now: func() time.Time { return time.Now().UTC() }}
}

// UseRunCallback switches AI polling to the sparse fallback used when the AI service calls back on completion.
func (s *ReplyRouterService) UseRunCallback() { s.callback = true }

// UsePlaybooks makes the router word a bot's AI replies with that bot's published playbook (tenant bot
// customization P1); a bot without one keeps the tenant AI instructions.
func (s *ReplyRouterService) UsePlaybooks(source BotPlaybookSource) { s.playbooks = source }

// Wake makes the bot worker's waiting AI run due now (the run ID is the decision ID), after the AI service reported
// that the run ended (P8b callback). The report carries no result and is not trusted: the worker reads the run with
// GetRun and rechecks everything. An unknown run or another tenant's run is ignored.
func (s *ReplyRouterService) Wake(ctx context.Context, tenant, runID string) *apperrors.Error {
	_, err := s.store.WakeBotDecision(ctx, tenant, runID, s.now())
	return err
}

func (s *ReplyRouterService) maxAttempts() int {
	if s.callback {
		return replyAICallbackAttempts
	}
	return replyAIMaxAttempts
}

func (s *ReplyRouterService) pollDelay(attempts int) time.Duration {
	if s.callback {
		return replyAICallbackFallback
	}
	return aiPollDelay(attempts)
}

// decide produces the candidate of the AI bot holding the turn (the only bot kind since EPIC-013 R3): a script match,
// else the AI. wait=true means an accepted AI run is still in progress.
func (s *ReplyRouterService) decide(ctx context.Context, job types.ReplyProposal, message types.MessagingMessage) (*types.ReplyCandidate, bool, *apperrors.Error) {
	// The bot's published playbook adds its rules and style (tenant bot customization P1/P2).
	var playbook *types.PlaybookContent
	if s.playbooks != nil && job.BotAgentID != "" {
		value, err := s.playbooks.BotPlaybook(ctx, job.TenantID, job.BotAgentID)
		if err != nil {
			return nil, false, err
		}
		playbook = value
	}
	media := message.ContentType == types.ContentUnsupportedMedia || message.ContentType == types.ContentMedia || strings.TrimSpace(message.Body) == ""
	versions, err := s.scripts.ActiveScriptVersions(ctx, job.TenantID)
	if err != nil {
		return nil, false, err
	}
	facts := ruleFacts{text: message.Body, media: media, now: s.now(), first: s.firstCustomerMessage(ctx, job, message)}
	plan, err := planReply(playbook, facts, message, versions, func(style replyStyle) (*types.ReplyCandidate, bool, *apperrors.Error) {
		return s.askAI(ctx, job, message, versions, style)
	})
	return plan.candidate, plan.wait, err
}

// firstCustomerMessage lazily reports whether the message is the first customer message of its session (a read
// failure counts as not first: the rule simply does not fire).
func (s *ReplyRouterService) firstCustomerMessage(ctx context.Context, job types.ReplyProposal, message types.MessagingMessage) func() bool {
	return func() bool {
		turn, err := s.store.Turn(ctx, job.TenantID, job.TurnID)
		if err != nil {
			return false
		}
		previous, err := s.store.RecentMessages(ctx, job.TenantID, job.ThreadID, message.ThreadSeq, replySessionLimit)
		if err != nil {
			return false
		}
		for _, item := range previous {
			if item.Direction == "inbound" && item.ThreadSeq >= turn.FirstSeq {
				return false
			}
		}
		return true
	}
}

func (s *ReplyRouterService) askAI(ctx context.Context, job types.ReplyProposal, message types.MessagingMessage, versions []types.ActiveScriptVersion, style replyStyle) (*types.ReplyCandidate, bool, *apperrors.Error) {
	last := job.Attempts+1 >= s.maxAttempts()
	var run types.AIRun
	var callErr error
	if job.Attempts > 0 {
		run, callErr = s.ai.GetRun(ctx, job.TenantID, job.ID)
	}
	// The first attempt starts the run. A later attempt starts it again when the AI service has no such run, i.e. an
	// earlier StartRun failed before the service committed it; StartRun is idempotent on the run ID (the job ID).
	if job.Attempts == 0 || errors.Is(callErr, types.ErrAIRunNotFound) {
		request, err := s.aiRequest(ctx, job, message, versions, style)
		if err != nil {
			return nil, false, err
		}
		run, callErr = s.ai.StartRun(ctx, request)
	}
	switch {
	case errors.Is(callErr, types.ErrAIUnavailable):
		return handoffCandidate("ai_error", "ai_unavailable"), false, nil
	case errors.Is(callErr, types.ErrAIRunConflict):
		// The run ID is held with different input: that run belongs to another basis and is never used.
		return handoffCandidate("ai_error", "ai_run_conflict"), false, nil
	case callErr != nil && last:
		return handoffCandidate("ai_error", "ai_unreachable"), false, nil
	case callErr != nil:
		return nil, true, nil
	}
	switch run.Status {
	case types.AIRunQueued, types.AIRunRunning:
		if !last {
			return nil, true, nil
		}
		// Best effort: the durable cancel revokes publication; a provider call may already have cost money.
		_ = s.ai.CancelRun(ctx, job.TenantID, job.ID)
		return handoffCandidate("ai_error", "ai_timeout"), false, nil
	case types.AIRunSucceeded:
	default:
		return handoffCandidate("ai_error", "ai_failed"), false, nil
	}
	candidate := aiCandidate(job, run, versions)
	// The router's reading of the customer's intent only labels the conversation (owner decision B1).
	candidate.CustomerIntent = types.ValidCustomerIntent(run.CustomerIntent)
	// The run's token use is kept on the proposal for tenant statistics; it never influences a decision.
	candidate.Usage = run.Usage.Bounded()
	return candidate, false, nil
}

// aiCandidate turns an untrusted AI run into a router decision. Script choices must name a currently active
// version and always use Go's stored content; free text must be within the channel limit.
func aiCandidate(job types.ReplyProposal, run types.AIRun, versions []types.ActiveScriptVersion) *types.ReplyCandidate {
	if run.ContextRevision != job.ContextRevision {
		return handoffCandidate("ai_error", "ai_basis_mismatch")
	}
	text := strings.TrimSpace(run.Text)
	textOK := text != "" && utf8.ValidString(text) && utf8.RuneCountInString(text) <= replyTextLimit
	switch run.Route {
	case "script":
		for _, version := range versions {
			if version.VersionID == run.ScriptID {
				return &types.ReplyCandidate{Route: types.RouteScript, Source: types.SourceScript, ScriptVersionID: version.VersionID, AIRunID: job.ID, Text: version.Content.Answer, Reason: "ai_selected_script"}
			}
		}
	case "generate":
		// AI-written text (a knowledge-grounded or legacy fact answer) waits for staff review, whatever the run's own
		// labels say, unless apply's AI answer policy allows it; its cited sources are kept for the reviewer.
		if textOK {
			return &types.ReplyCandidate{Route: types.RouteAnswer, Source: types.SourceAI, AIRunID: job.ID, Text: text, Reason: safeReason(run.Reason),
				CitedSourceIDs: safeCitations(run.CitedSourceIDs), RequiresReview: true, Router: run.Router,
				RouterFallbackReason: run.RouterFallbackReason, RouteProbability: run.RouteProbability, Confidence: run.Confidence,
				Simulated: run.Simulated}
		}
	case "clarify":
		// A model-written clarifying question carries requires_review (or candidate_kind generated) and is then never
		// sent automatically; the AI service's static clarifying question may be.
		if textOK {
			return &types.ReplyCandidate{Route: types.RouteClarify, Source: types.SourceAI, AIRunID: job.ID, Text: text, Reason: safeReason(run.Reason),
				CitedSourceIDs: safeCitations(run.CitedSourceIDs), RequiresReview: run.RequiresReview || run.CandidateKind == "generated"}
		}
	case "human":
		// The AI may suggest one of its handoff categories; anything else reads as insufficient information.
		reason := "insufficient_information"
		if aiHandoffReasons[run.HandoffReason] {
			reason = run.HandoffReason
		}
		candidate := handoffCandidate(reason, safeReason(run.Reason))
		candidate.AIRunID = job.ID
		return candidate
	}
	candidate := handoffCandidate("insufficient_information", safeReason(run.Reason))
	candidate.AIRunID = job.ID
	return candidate
}

// aiHandoffReasons are the handover categories the AI service may propose (a subset of the handoff_reason check:
// staff_handoff and bot_off are Go-owned).
var aiHandoffReasons = map[string]bool{"customer_requested_staff": true, "insufficient_information": true, "ai_error": true, "business_review": true}

// replyCitationLimit is the AI contract's cited source cap.
const replyCitationLimit = 20

// safeCitations keeps well-formed, distinct cited source IDs (kind:id with a known kind and an identifier-only id, or
// a live tool record tool:product:id / tool:order:id). Citations only label a proposal for review; they never authorize
// anything.
func safeCitations(values []string) []string {
	var result []string
	seen := map[string]bool{}
	for _, value := range values {
		kind, id, ok := strings.Cut(value, ":")
		if kind == types.CitationKindTool {
			kind, id, ok = strings.Cut(id, ":")
			ok = ok && toolCitationKinds[kind]
		} else {
			ok = ok && citationKinds[kind]
		}
		if !ok || seen[value] || len(result) == replyCitationLimit || id == "" || len(id) > 100 {
			continue
		}
		valid := true
		for _, r := range id {
			if !(r == '_' || r == '-' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
				valid = false
				break
			}
		}
		if valid {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}

// toolCitationKinds are the record kinds of the bot's live tools (BotToolService).
var toolCitationKinds = map[string]bool{types.KnowledgeSourceProduct: true, types.CitationKindOrder: true}

var citationKinds = map[string]bool{types.KnowledgeSourceProduct: true, types.KnowledgeSourceDocument: true, types.KnowledgeSourceScript: true, "fact": true}

func handoffCandidate(handoffReason, reason string) *types.ReplyCandidate {
	return &types.ReplyCandidate{Route: types.RouteHandoff, HandoffReason: handoffReason, Reason: reason}
}

// safeReason keeps an AI decision category only when it is a short identifier.
func safeReason(value string) string {
	if value == "" || len(value) > 64 {
		return "ai_decision"
	}
	for _, r := range value {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return "ai_decision"
		}
	}
	return value
}

func (s *ReplyRouterService) aiRequest(ctx context.Context, job types.ReplyProposal, message types.MessagingMessage, versions []types.ActiveScriptVersion, style replyStyle) (types.AIRunRequest, *apperrors.Error) {
	// The owner's AI instructions shape the wording of the AI candidate. A failed read fails the attempt (the job
	// stays due and is retried) rather than starting a run without them.
	instructions, err := s.replyInstructions(ctx, job, style)
	if err != nil {
		return types.AIRunRequest{}, err
	}
	// The history is the thread's recent messages across sessions (E9): a bot that gets a conversation back still sees
	// what the person wrote, and a bot asked by a member sees what the customer wrote while the thread waited.
	previous, err := s.store.RecentMessages(ctx, job.TenantID, job.ThreadID, message.ThreadSeq, replySessionLimit)
	if err != nil {
		return types.AIRunRequest{}, err
	}
	request := buildAIRequest(job, message, sessionHistory(previous), versions, instructions)
	if style.playbook != nil {
		request.DisabledTools = append([]string(nil), style.playbook.DisabledTools...)
		request.KnowledgeTags = style.playbook.KnowledgeTagKeys()
	}
	return request, nil
}

// buildAIRequest assembles an AI run request from the decision, its message, the session history, the active
// scripts and the style guidance (shared by the bot worker and the playbook playground).
func buildAIRequest(job types.ReplyProposal, message types.MessagingMessage, history []types.AIHistoryItem, versions []types.ActiveScriptVersion, instructions string) types.AIRunRequest {
	// The active scripts are the authorized snapshot for the OPEN model-based script evaluation: the AI service
	// may pick one (route script), and Go then uses that version's stored content.
	scripts := make([]types.AIScript, 0, min(len(versions), replyAIScriptLimit))
	for _, version := range versions {
		if len(scripts) == replyAIScriptLimit {
			break
		}
		trigger := []rune(strings.Join(version.Content.Triggers, ", "))
		if len(trigger) > 200 {
			trigger = trigger[:200]
		}
		scripts = append(scripts, types.AIScript{ID: version.VersionID, Trigger: string(trigger), Text: version.Content.Answer})
	}
	body := []rune(message.Body)
	if len(body) > 8000 {
		body = body[:8000]
	}
	// Generation and knowledge answers are opted in: the AI service answers only from the tenant knowledge Go pushed
	// (products, active scripts, knowledge documents) and every such answer comes back requiring review: it is a
	// pending proposal that auto_send mode sends at once (autoSendEligible).
	return types.AIRunRequest{TenantID: job.TenantID, RunID: job.ID, TurnID: job.TurnID, ContextRevision: job.ContextRevision,
		Message: string(body), Scripts: scripts, History: history, AllowGeneration: true,
		AllowKnowledgeAnswer: true, Constraints: instructionConstraints(instructions)}
}

// replyInstructions is the style guidance of the decision's bot: its published playbook, else the tenant's AI
// instructions, followed by the guidance of the playbook's instruct rules for this message. A failed read fails the
// attempt (retried) rather than starting a run with the wrong style.
func (s *ReplyRouterService) replyInstructions(ctx context.Context, job types.ReplyProposal, style replyStyle) (string, *apperrors.Error) {
	return styleInstructions(ctx, s.instructions, job.TenantID, style)
}

// styleInstructions renders the style guidance of a request (see replyInstructions).
func styleInstructions(ctx context.Context, tenantInstructions AIInstructionsSource, tenant string, style replyStyle) (string, *apperrors.Error) {
	text := ""
	if style.playbook != nil {
		text = style.playbook.Instructions()
	} else {
		value, err := tenantInstructions.TenantInstructions(ctx, tenant)
		if err != nil {
			return "", err
		}
		text = value
	}
	for _, extra := range style.extra {
		text = strings.TrimSpace(text + "\nFor this message: " + extra)
	}
	return text, nil
}

// instructionConstraints splits the owner's AI instructions into AI run constraints: consecutive lines are merged
// while a chunk stays within replyAIConstraintRunes, a longer line is hard-split at that length, chunks are trimmed,
// chunks with nothing visible are skipped and at most replyAIConstraintLimit are kept (the rest is dropped).
func instructionConstraints(text string) []string {
	var chunks []string
	var current []rune
	flush := func() {
		chunk := strings.TrimSpace(string(current))
		current = current[:0]
		if len(chunks) < replyAIConstraintLimit && visibleText(chunk) {
			chunks = append(chunks, chunk)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		runes := []rune(line)
		for len(runes) > replyAIConstraintRunes {
			// Split a long line at its last space within the limit, so no word is cut (the AI service joins
			// chunks with a newline); only a line without spaces is cut at the limit itself.
			cut := replyAIConstraintRunes
			for i := replyAIConstraintRunes; i > 0; i-- {
				if unicode.IsSpace(runes[i]) {
					cut = i
					break
				}
			}
			flush()
			current = append(current, runes[:cut]...)
			flush()
			runes = runes[cut:]
		}
		if len(current) > 0 && len(current)+1+len(runes) > replyAIConstraintRunes {
			flush()
		}
		if len(current) > 0 {
			current = append(current, '\n')
		}
		current = append(current, runes...)
	}
	flush()
	return chunks
}

// visibleText reports whether text keeps a character the AI service does not strip: it drops control and format
// characters and surrounding whitespace, and rejects a constraint left empty.
func visibleText(text string) bool {
	for _, r := range text {
		if !unicode.IsSpace(r) && !unicode.IsControl(r) && !unicode.Is(unicode.Cf, r) {
			return true
		}
	}
	return false
}

// sessionHistory turns the thread's earlier messages (oldest first, across sessions) into AI history, within
// replySessionChars, keeping the newest messages when they do not fit. Empty bodies (media placeholders) and
// outbound messages that failed to reach the customer are left out; each item keeps its message id, which the AI
// service uses to key its session summary cache.
func sessionHistory(previous []types.MessagingMessage) []types.AIHistoryItem {
	history := make([]types.AIHistoryItem, 0, len(previous))
	budget := replySessionChars
	for i := len(previous) - 1; i >= 0 && budget > 0; i-- {
		item := previous[i]
		text := []rune(strings.TrimSpace(item.Body))
		if len(text) == 0 || (item.Direction == "outbound" && item.DeliveryStatus == "failed") {
			continue
		}
		if len(text) > replyTextLimit {
			text = text[:replyTextLimit]
		}
		if len(text) > budget {
			break
		}
		budget -= len(text)
		role := "assistant"
		if item.Direction == "inbound" {
			role = "user"
		}
		history = append(history, types.AIHistoryItem{ID: item.ID, Role: role, Text: string(text)})
	}
	slices.Reverse(history)
	return history
}

// aiPollDelay is the wait before the next poll of an AI run after attempts polls: 250 ms doubling to 2 s.
func aiPollDelay(attempts int) time.Duration {
	delay := replyAIPollFirst
	for i := 1; i < attempts && delay < replyAIPollDelay; i++ {
		delay *= 2
	}
	return min(delay, replyAIPollDelay)
}

// autoSendEligible is the auto_send gate for a candidate. In auto_send mode the bot sends every real candidate itself
// (owner decision 2026-12-06, replacing D2 and the 2026-11-30 and 2026-12-04 opt-ins): scripts, clarifying questions
// and AI answers, with no readiness bar, per-bot opt-in, playbook test gate or daily cap. A simulated (shadow)
// candidate and a handoff are never sent. Two content holds stay: a candidate whose text shows an internal identifier
// (owner decision B2) and a reply a playbook rule marks require_review wait for staff. Apply still checks BOT_ACTIVE,
// the inbox routing rule, script activity and fencing.
func autoSendEligible(candidate types.ReplyCandidate) bool {
	if candidate.Route == types.RouteHandoff || candidate.Simulated || candidate.Reason == ReasonInternalIDInText || candidate.Reason == ReasonPlaybookReview {
		return false
	}
	// A script is never model-written, so its RequiresReview comes only from a require_review rule.
	return !(candidate.Source == types.SourceScript && candidate.RequiresReview)
}

// insertBotDraft records a pending proposal's candidate as its session's pending draft, authored by the bot, and links
// it to the proposal (the caller saves the proposal). The draft is not history and sends nothing; it carries no
// session: its proposal names it.
func insertBotDraft(ctx context.Context, r repository.MessagingStore, turn types.MessagingTurn, p *types.ReplyProposal, now time.Time) *apperrors.Error {
	id := messagingID()
	draft := types.MessagingMessage{
		ID: id, TenantID: turn.TenantID, ThreadID: turn.ThreadID, Direction: "outbound", ActorID: types.BotActorID,
		Body: p.Text, RequestKey: id, RequestHash: messagingHash(struct{ Draft, Proposal string }{id, p.ID}), Status: types.MessageStatusDraft,
		CreatedAt: now, ContentType: types.ContentText, DraftState: types.DraftPending, CitedSourceIDs: p.CitedSourceIDs,
	}
	if err := r.InsertMessage(ctx, &draft); err != nil {
		return err
	}
	p.DraftMessageID = id
	return nil
}

// decideJob records the decision for one routing job (status routing, read under the thread lock) on its session, for
// a bot agent's send action (P8a): a fenced or bot-off job is superseded (or handed to the team), a handover closes
// the bot's session and leaves the thread waiting, and a candidate becomes a pending proposal with its draft or, with
// automatic sending and only when every gate passes, an automatic send. It saves the proposal and reports whether a
// decision was made (false only when a bot-off pre-check raced with the bot being turned on again and the job was
// requeued).
//
// The bot's own decision is made on its open bot session; a member's request (p.RequestedBy) is answered with a draft
// on the bot's session or on that member's own session, and never sends or hands anything over.
func decideJob(ctx context.Context, r repository.MessagingStore, thread *types.MessagingThread, turn *types.MessagingTurn, routing types.AgentRouting, p *types.ReplyProposal, candidate *types.ReplyCandidate, now time.Time) (bool, *apperrors.Error) {
	p.Version++
	p.UpdatedAt = now
	person := p.RequestedBy != ""
	botSession := turn.BotSession()
	memberSession := turn.Open() && turn.HandlerKind == types.HandlerMember
	// A session that closed, or a newer customer message in it, fences the job (design section 4.5).
	fenced := p.Stale(*turn) || turn.ContextRevision != p.ContextRevision
	botOff := !routing.BotOn()
	if candidate == nil && !fenced && !botOff {
		// route() saw the bot off and made no decision, but the owner turned it on again before this commit: the
		// job is still current, so it is requeued for an immediate fresh decision instead of being dropped.
		p.AvailableAt = now
		return false, r.SaveProposal(ctx, *p)
	}
	decided := true
	if candidate != nil {
		p.Route, p.Source, p.ScriptVersionID, p.AIRunID, p.Text, p.Reason = candidate.Route, candidate.Source, candidate.ScriptVersionID, candidate.AIRunID, candidate.Text, candidate.Reason
		p.CitedSourceIDs = candidate.CitedSourceIDs
		p.Usage = candidate.Usage
	}
	// A handover closes the bot's session; this proposal is the session's live one and is saved below, so it is kept.
	handoff := func(reason, routerReason string) *apperrors.Error {
		return botHandoff(ctx, r, thread, turn, reason, map[string]any{"router_reason": routerReason, "proposal_id": p.ID}, true, now)
	}
	switch {
	case fenced:
		// The session ended or its context changed while the job waited: the output belongs to an old basis.
		supersede(p, "")
	case botOff && botSession && !person:
		// The owner disabled the bot after this customer message was queued: drop the job and hand the unanswered
		// message to the team, as the next customer message would.
		supersede(p, types.HandoffReasonBotOff)
		p.Status, p.Route = types.ProposalHandedOff, types.RouteHandoff
		if err := handoff(types.HandoffReasonBotOff, types.HandoffReasonBotOff); err != nil {
			return false, err
		}
	case botOff:
		// A person's request while the bot is off: nothing is proposed.
		supersede(p, types.HandoffReasonBotOff)
	case candidate.Route == types.RouteHandoff && botSession && !person:
		p.Status = types.ProposalHandedOff
		if err := handoff(candidate.HandoffReason, candidate.Reason); err != nil {
			return false, err
		}
	case candidate.Route == types.RouteHandoff:
		// A person asked for a proposal (staff already involved): nothing to propose, the session is unchanged.
		p.Status = types.ProposalNoCandidate
	case botSession || (memberSession && person):
		p.Status = types.ProposalPending
		eligible := autoSendEligible(*candidate)
		if botSession && !person && routing.AutoSend() && eligible {
			active := true
			var err *apperrors.Error
			if p.Source == types.SourceScript {
				// The script may have been deactivated or archived after the router read it; only a version
				// that is still active may be sent automatically.
				if active, err = r.ScriptVersionActive(ctx, p.TenantID, p.ScriptVersionID); err != nil {
					return false, err
				}
			}
			if !active {
				// The source answer is no longer authorized: the proposal is never sendable, and the customer's
				// message would otherwise sit unanswered on a bot session nobody watches, so hand it to the team
				// (the same reason as an AI-selected script that no longer exists).
				supersede(p, "script_inactive")
				p.Status, p.Route = types.ProposalHandedOff, types.RouteHandoff
				if err := handoff("insufficient_information", "script_inactive"); err != nil {
					return false, err
				}
			} else {
				sent, reason, err := autoSend(ctx, r, thread, turn, *p, now)
				if err != nil {
					return false, err
				}
				if sent != nil {
					p.Status, p.SentMessageID, p.DecidedBy = types.ProposalAutoSent, sent.ID, types.BotActorID
				} else {
					p.Reason = reason
				}
			}
		}
		// A proposal left pending on the bot's session waits for staff review: the session does not expire until
		// the proposal is sent, discarded or superseded (E6).
		if p.Status == types.ProposalPending && botSession && !turn.ReviewPending {
			turn.ReviewPending = true
			turn.Version++
			if err := r.SaveTurn(ctx, *turn); err != nil {
				return false, err
			}
		}
	default:
		supersede(p, "")
	}
	if p.Status == types.ProposalPending {
		// The candidate waits for review as a draft (P6); the draft follows the proposal from here on.
		if err := insertBotDraft(ctx, r, *turn, p, now); err != nil {
			return false, err
		}
	}
	return decided, r.SaveProposal(ctx, *p)
}

// supersede records a job or proposal as never sendable, keeping no candidate text; reason replaces the decision
// reason when set.
func supersede(p *types.ReplyProposal, reason string) {
	p.Status = types.ProposalSuperseded
	p.Text, p.Source, p.ScriptVersionID, p.CitedSourceIDs = "", "", "", nil
	if reason != "" {
		p.Reason = reason
	}
}

// autoSend sends a proposal as the bot. The caller holds the thread lock and has verified the bot's open session at
// the proposal's revision. A real-channel conversation whose connection is not active is left as a pending proposal
// (reason returned) instead of failing.
func autoSend(ctx context.Context, r repository.MessagingStore, thread *types.MessagingThread, turn *types.MessagingTurn, p types.ReplyProposal, now time.Time) (*types.MessagingMessage, string, *apperrors.Error) {
	hash := messagingHash(struct{ Actor, Turn, Proposal, Text string }{types.BotActorID, turn.ID, p.ID, p.Text})
	message, intentID, reason, err := recordProposalReply(ctx, r, thread, turn, types.BotActorID, p.Text, p.ID, hash, now)
	if err != nil || message == nil {
		return nil, reason, err
	}
	if err := r.Audit(ctx, turn.TenantID, types.BotActorID, "messaging.bot_auto_send", "messaging_turn", turn.ID, map[string]any{
		"proposal_id": p.ID, "message_id": message.ID, "intent_id": intentID, "route": p.Route, "source": p.Source,
		"script_version_id": p.ScriptVersionID, "ai_run_id": p.AIRunID, "cited_source_ids": p.CitedSourceIDs,
	}); err != nil {
		return nil, "", err
	}
	return message, "", nil
}

// recordProposalReply writes a proposal's reply into the open session given: a real channel thread gets a pending
// delivery intent (activity counts only once the connector confirms it), a simulator thread a simulated message (a
// confirmed send). It advances the session's version and context revision and saves the session and thread. message
// is nil with a reason when the channel connection cannot send.
func recordProposalReply(ctx context.Context, r repository.MessagingStore, thread *types.MessagingThread, turn *types.MessagingTurn, actor, text, key, hash string, now time.Time) (message *types.MessagingMessage, intentID, reason string, failure *apperrors.Error) {
	if thread.ConnectionID != "" {
		conn, err := r.SendConnection(ctx, thread.TenantID, thread.ConnectionID)
		if err != nil {
			return nil, "", "", err
		}
		if conn.Status != types.ChannelStatusActive || !conn.Enabled {
			return nil, "", "channel_unavailable", nil
		}
		message, intentID, failure = enqueueChannelReply(ctx, r, *conn, *thread, actor, text, key, hash, now)
		if failure != nil {
			return nil, "", "", failure
		}
	} else {
		message = &types.MessagingMessage{ID: messagingID(), TenantID: thread.TenantID, ThreadID: thread.ID, Direction: "outbound", ActorID: actor, Body: text, RequestKey: key, RequestHash: hash, Status: "simulated", CreatedAt: now}
		if err := r.InsertMessage(ctx, message); err != nil {
			return nil, "", "", err
		}
		turn.LastActivityAt = now
	}
	turn.Version++
	turn.ContextRevision++
	if err := r.SaveTurn(ctx, *turn); err != nil {
		return nil, "", "", err
	}
	thread.UpdatedAt = now
	if err := r.SaveThread(ctx, *thread); err != nil {
		return nil, "", "", err
	}
	return message, intentID, "", nil
}

package service

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// Placeholders of customer data masked out of review examples. The AI ingest masks phones, emails and addresses again.
const (
	reviewMaskName  = "[TÊN KHÁCH]"
	reviewMaskOrder = "[MÃ ĐƠN]"
	reviewMaskPhone = "[SĐT]"
	reviewMaskEmail = "[EMAIL]"
)

var (
	reviewEmail = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
	// Phone-like digit runs (9–12 digits, optional +84 and . - or space separators).
	reviewPhone = regexp.MustCompile(`(?:\+?84|0)(?:[\s.\-]?\d){8,10}\b`)
)

// reviewOrdersScanned bounds the conversation's orders whose numbers are masked.
const reviewOrdersScanned = 50

// maskReviewText removes customer personal data from a review example text (owner rule 2026-12-04: customer data
// never reaches the AI): the customer's display name and given name, the conversation's order numbers, emails and
// phones. names and orders are matched case-insensitively as whole words.
func maskReviewText(text string, names, orders []string) string {
	text = reviewEmail.ReplaceAllString(text, reviewMaskEmail)
	for _, order := range orders {
		text = replaceWord(text, order, reviewMaskOrder)
	}
	text = reviewPhone.ReplaceAllString(text, reviewMaskPhone)
	for _, name := range names {
		text = replaceWord(text, name, reviewMaskName)
	}
	return text
}

// replaceWord replaces whole-word, case-insensitive occurrences of value (at least 2 characters).
func replaceWord(text, value, mask string) string {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) < 2 {
		return text
	}
	pattern, err := regexp.Compile(`(?i)(^|[^\p{L}\p{N}])` + regexp.QuoteMeta(value) + `($|[^\p{L}\p{N}])`)
	if err != nil {
		return text
	}
	// Overlapping matches share a separator, so repeat until stable (bounded by the text length).
	for i := 0; i < 8; i++ {
		next := pattern.ReplaceAllString(text, "${1}"+mask+"${2}")
		if next == text {
			break
		}
		text = next
	}
	return text
}

// customerNames are the display name and, when it has several words, its last word (the given name staff use).
func customerNames(display string) []string {
	display = strings.TrimSpace(display)
	if display == "" {
		return nil
	}
	names := []string{display}
	if words := strings.Fields(display); len(words) > 1 {
		names = append(names, words[len(words)-1])
	}
	return names
}

func clipRunes(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}

// recordReviewExample keeps a staff decision on an AI answer or clarifying question as a review example (owner
// decision 2026-12-04) in the caller's transaction, and enqueues its knowledge sync. Script proposals, stale
// decisions and customer messages without text (media) are not examples. outcome is sent, edited or discarded;
// final is the sent text (empty when discarded).
func recordReviewExample(ctx context.Context, r repository.MessagingStore, turn types.MessagingTurn, p types.ReplyProposal, outcome, final, actor string, now time.Time) *apperrors.Error {
	if p.Source != types.SourceAI || (p.Route != types.RouteAnswer && p.Route != types.RouteClarify) || strings.TrimSpace(p.Text) == "" || p.TriggerMessageID == "" {
		return nil
	}
	question, err := r.Message(ctx, turn.TenantID, p.TriggerMessageID)
	if err != nil {
		return err
	}
	if question == nil || strings.TrimSpace(question.Body) == "" {
		return nil
	}
	thread, err := r.Thread(ctx, turn.TenantID, turn.ThreadID, false)
	if err != nil {
		return err
	}
	orders, err := r.ThreadOrders(ctx, turn.TenantID, turn.ThreadID, reviewOrdersScanned)
	if err != nil {
		return err
	}
	numbers := make([]string, 0, len(orders))
	for _, order := range orders {
		numbers = append(numbers, order.OrderNumber)
	}
	names := customerNames(thread.DisplayName)
	mask := func(text string, limit int) string {
		return clipRunes(strings.TrimSpace(maskReviewText(text, names, numbers)), limit)
	}
	example := types.ReviewExample{
		ID: messagingID(), TenantID: turn.TenantID, ProposalID: p.ID, Outcome: outcome,
		Question: mask(question.Body, types.ReviewExampleMaxQuestion), AIText: mask(p.Text, types.ReviewExampleMaxText),
		FinalText: mask(final, types.ReviewExampleMaxText), ReviewedBy: actor, Priority: types.ReviewPriorityNormal,
		Revision: 1, CreatedAt: now, UpdatedAt: now,
	}
	if example.Question == "" {
		return nil
	}
	inserted, err := r.InsertReviewExample(ctx, example)
	if err != nil || !inserted {
		return err
	}
	return r.EnqueueKnowledgeSync(ctx, turn.TenantID, types.KnowledgeSourceReview, example.ID, now)
}

func reviewExampleID(ctx context.Context, id string) *apperrors.Error {
	if _, err := uuid.Parse(id); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("invalid review example ID")
	}
	return nil
}

// ListReviewExamples returns live review examples, filtered by outcome and sorted newest first or by priority. Every
// active member reads them; only the owner changes them.
func (s *KnowledgeService) ListReviewExamples(ctx context.Context, tenant, actor string, query types.ReviewExampleQuery) (types.ReviewExamplePage, *apperrors.Error) {
	if query.Outcome != "" && !types.ValidReviewOutcome(query.Outcome) {
		return types.ReviewExamplePage{}, apperrors.ErrBadRequest(ctx).SetDetail("outcome must be sent, edited or discarded")
	}
	if query.Sort == "" {
		query.Sort = "newest"
	}
	if query.Sort != "newest" && query.Sort != "priority" {
		return types.ReviewExamplePage{}, apperrors.ErrBadRequest(ctx).SetDetail("sort must be newest or priority")
	}
	var result types.ReviewExamplePage
	err := s.within(ctx, tenant, actor, false, func(r repository.KnowledgeDocumentStore, scope types.MessagingScope) *apperrors.Error {
		limit, offset := pageBounds(query.Page, query.Size)
		items, total, err := r.ReviewExamples(ctx, tenant, query, limit, offset)
		if err != nil {
			return err
		}
		result = types.ReviewExamplePage{Items: items, Total: total, CanManage: scope.Owner}
		return nil
	})
	return result, err
}

// UpdateReviewExamplePriority sets an example's priority (0 low, 1 normal, 2 high) at the revision the owner saw and
// re-syncs it to the AI knowledge (the priority is an attribute, so nothing is re-embedded).
func (s *KnowledgeService) UpdateReviewExamplePriority(ctx context.Context, tenant, actor, id string, priority int, expected int64) (*types.ReviewExample, *apperrors.Error) {
	if err := reviewExampleID(ctx, id); err != nil {
		return nil, err
	}
	if priority < types.ReviewPriorityLow || priority > types.ReviewPriorityHigh {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("priority must be 0 (low), 1 (normal) or 2 (high)")
	}
	var result *types.ReviewExample
	err := s.within(ctx, tenant, actor, true, func(r repository.KnowledgeDocumentStore, _ types.MessagingScope) *apperrors.Error {
		example, err := r.ReviewExample(ctx, tenant, id, true)
		if err != nil {
			return err
		}
		if example.Revision != expected {
			return apperrors.ErrConflict(ctx, "review example", "changed; refresh before retrying")
		}
		if example.Priority == priority {
			result = example
			return nil
		}
		before := example.Priority
		example.Priority, example.Revision, example.UpdatedAt = priority, example.Revision+1, s.now()
		if err := r.SaveReviewExample(ctx, *example); err != nil {
			return err
		}
		if err := r.EnqueueKnowledgeSync(ctx, tenant, types.KnowledgeSourceReview, id, example.UpdatedAt); err != nil {
			return err
		}
		result = example
		return r.Audit(ctx, tenant, actor, "knowledge.review_example_priority_changed", "reply_review_example", id, map[string]any{
			"before": before, "after": priority, "revision": example.Revision,
		})
	})
	return result, err
}

// DeleteReviewExample removes an example (tombstone) at the revision the owner saw; the sync removes it from the AI.
func (s *KnowledgeService) DeleteReviewExample(ctx context.Context, tenant, actor, id string, expected int64) *apperrors.Error {
	if err := reviewExampleID(ctx, id); err != nil {
		return err
	}
	return s.within(ctx, tenant, actor, true, func(r repository.KnowledgeDocumentStore, _ types.MessagingScope) *apperrors.Error {
		example, err := r.ReviewExample(ctx, tenant, id, true)
		if err != nil {
			return err
		}
		if example.Revision != expected {
			return apperrors.ErrConflict(ctx, "review example", "changed; refresh before retrying")
		}
		now := s.now()
		example.Revision, example.UpdatedAt, example.DeletedAt = example.Revision+1, now, &now
		if err := r.SaveReviewExample(ctx, *example); err != nil {
			return err
		}
		if err := r.EnqueueKnowledgeSync(ctx, tenant, types.KnowledgeSourceReview, id, now); err != nil {
			return err
		}
		return r.Audit(ctx, tenant, actor, "knowledge.review_example_deleted", "reply_review_example", id, map[string]any{"revision": example.Revision})
	})
}

// reviewKnowledge ingests a live example as a review source: the masked question embeds (so similar questions find
// it); the AI reply, staff reply, outcome and priority are attributes the answer model reads as guidance.
func reviewKnowledge(example *types.ReviewExample) types.KnowledgeSource {
	if example == nil {
		return types.KnowledgeSource{Revision: knowledgeGoneRevision}
	}
	if example.DeletedAt != nil {
		return types.KnowledgeSource{Revision: example.Revision}
	}
	attributes := map[string]string{
		"outcome":  example.Outcome,
		"priority": []string{"low", "normal", "high"}[example.Priority],
		"ai_reply": clipRunes(example.AIText, 500),
	}
	if example.FinalText != "" {
		attributes["staff_reply"] = clipRunes(example.FinalText, 500)
	}
	return types.KnowledgeSource{Revision: example.Revision, Upsert: &types.KnowledgeUpsert{SourceType: types.KnowledgeSourceReview,
		SourceID: example.ID, Revision: example.Revision, Title: "", Body: "Khách hỏi: " + example.Question, Attributes: attributes}}
}

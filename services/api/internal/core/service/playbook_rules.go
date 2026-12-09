package service

import (
	"slices"
	"strings"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

// Playbook rules (tenant bot customization P2, design 2026-12-06). The bot worker checks an AI bot's published rules
// in order. Rules without intents are checked before anything else (they may answer, hand off, instruct the AI or
// require review); rules with intents are checked on the AI's candidate, since the customer's intent comes from the
// bot's router (owner decision B1). A rule only chooses among what a bot may already do: an active script, a handoff,
// extra wording guidance, or a stricter review. Conversation still authorizes and decides every send.

// ReasonPlaybookRule is the decision reason of a candidate a playbook rule chose.
const ReasonPlaybookRule = "playbook_rule"

// ruleFacts is what rules can see about the customer's message.
type ruleFacts struct {
	text  string
	media bool
	now   time.Time
	// first reports whether the message is the first customer message of the conversation; read lazily.
	first func() bool
}

// ruleMatch is the outcome of checking rules: the matching terminal rules in order (reply_script, handoff), the
// guidance of matching instruct rules and whether a matching rule requires review.
type ruleMatch struct {
	terminal     []types.PlaybookRule
	instructions []string
	review       bool
	// fired lists the IDs of the matching non-terminal rules (instruct, require_review), in order.
	fired []string
}

// matchRules checks the enabled rules of one stage: before the AI (rules without intents) or on the AI's candidate
// (rules with intents, matched against intent).
func matchRules(content *types.PlaybookContent, facts ruleFacts, afterAI bool, intent string) ruleMatch {
	var result ruleMatch
	if content == nil {
		return result
	}
	for _, rule := range content.Rules {
		if !rule.Enabled || (len(rule.When.Intents) > 0) != afterAI || !ruleHolds(rule.When, content.Hours, facts, intent) {
			continue
		}
		switch rule.Then.Action {
		case types.RuleActionReplyScript, types.RuleActionHandoff:
			result.terminal = append(result.terminal, rule)
		case types.RuleActionInstruct:
			result.instructions = append(result.instructions, rule.Then.Text)
			result.fired = append(result.fired, rule.ID)
		case types.RuleActionRequireReview:
			result.review = true
			result.fired = append(result.fired, rule.ID)
		}
	}
	return result
}

func ruleHolds(when types.PlaybookRuleWhen, hours *types.PlaybookHours, facts ruleFacts, intent string) bool {
	if len(when.Intents) > 0 && !slices.Contains(when.Intents, intent) {
		return false
	}
	if when.HasMedia && !facts.media {
		return false
	}
	if when.OutsideHours && (hours == nil || !outsideHours(*hours, facts.now)) {
		return false
	}
	if len(when.Keywords) > 0 && !anyKeyword(facts.text, when.Keywords) {
		return false
	}
	// Checked last: it may read the conversation.
	if when.FirstMessage && (facts.first == nil || !facts.first()) {
		return false
	}
	return true
}

// anyKeyword reports whether a keyword phrase occurs as whole words, ignoring case and Vietnamese diacritics.
func anyKeyword(text string, keywords []string) bool {
	padded := " " + foldSearch(text) + " "
	for _, keyword := range keywords {
		if phrase := foldSearch(keyword); phrase != "" && strings.Contains(padded, " "+phrase+" ") {
			return true
		}
	}
	return false
}

// outsideHours reports whether now is outside the shop's opening hours (a day not listed, or before Open or from
// Close on a listed day), in the shop's time zone. An unloadable zone (validated on save) counts as open.
func outsideHours(hours types.PlaybookHours, now time.Time) bool {
	location, err := time.LoadLocation(hours.Timezone)
	if err != nil {
		return false
	}
	local := now.In(location)
	day := int(local.Weekday())
	if day == 0 {
		day = 7
	}
	if !slices.Contains(hours.Days, day) {
		return true
	}
	clock := local.Format("15:04")
	return clock < hours.Open || clock >= hours.Close
}

// ruleCandidate turns a terminal rule into a candidate: an active version of its script (Go's stored text) or a
// handoff to staff. nil when the rule's script is not active (the rule is skipped).
func ruleCandidate(rule types.PlaybookRule, versions []types.ActiveScriptVersion) *types.ReplyCandidate {
	switch rule.Then.Action {
	case types.RuleActionHandoff:
		return handoffCandidate("business_review", ReasonPlaybookRule)
	case types.RuleActionReplyScript:
		for _, version := range versions {
			if version.ScriptID == rule.Then.ScriptID {
				return &types.ReplyCandidate{Route: types.RouteScript, Source: types.SourceScript, ScriptVersionID: version.VersionID,
					Text: version.Content.Answer, Reason: ReasonPlaybookRule}
			}
		}
	}
	return nil
}

// firstTerminal is the candidate of the first terminal rule that yields one, and that rule's ID.
func firstTerminal(rules []types.PlaybookRule, versions []types.ActiveScriptVersion) (*types.ReplyCandidate, string) {
	for _, rule := range rules {
		if candidate := ruleCandidate(rule, versions); candidate != nil {
			return candidate, rule.ID
		}
	}
	return nil, ""
}

// replyPlan is a decision with its trace: the IDs of the rules that shaped it, in order.
type replyPlan struct {
	candidate *types.ReplyCandidate
	wait      bool
	rules     []string
	// hash is the content hash of the playbook that was applied; empty without one.
	hash string
}

// traced records the playbook content and the rules behind the candidate (audit only).
func (p replyPlan) traced() replyPlan {
	if p.hash != "" && p.candidate != nil {
		p.candidate.PlaybookHash, p.candidate.RuleIDs = p.hash, p.rules
	}
	return p
}

// planReply is the decision core shared by the bot worker and the playbook playground: rules before the AI, the
// media handoff, script triggers, then the AI (ask) and the intent rules on its candidate. ask returns wait=true
// while the AI run is still in progress.
func planReply(playbook *types.PlaybookContent, facts ruleFacts, message types.MessagingMessage, versions []types.ActiveScriptVersion, kind string,
	ask func(replyStyle) (*types.ReplyCandidate, bool, *apperrors.Error)) (replyPlan, *apperrors.Error) {
	before := matchRules(playbook, facts, false, "")
	plan := replyPlan{rules: append([]string{}, before.fired...)}
	if playbook != nil {
		plan.hash = playbook.Hash()
	}
	reviewed := func(candidate *types.ReplyCandidate, review bool) replyPlan {
		// A rule may only make the reply stricter: it then waits for staff review.
		if review && candidate.Route != types.RouteHandoff {
			candidate.RequiresReview = true
			if candidate.Source == types.SourceAI {
				candidate.Reason = ReasonPlaybookReview
			}
		}
		plan.candidate = candidate
		return plan.traced()
	}
	if candidate, id := firstTerminal(before.terminal, versions); candidate != nil {
		plan.rules = append(plan.rules, id)
		return reviewed(candidate, before.review), nil
	}
	// The bot reads text only: media (stored or not) goes to staff.
	if facts.media {
		plan.candidate = handoffCandidate("insufficient_information", "unsupported_media")
		return plan.traced(), nil
	}
	if version, ok := MatchScript(message.Body, versions); ok {
		return reviewed(&types.ReplyCandidate{Route: types.RouteScript, Source: types.SourceScript, ScriptVersionID: version.VersionID, Text: version.Content.Answer, Reason: "script_trigger_match"}, before.review), nil
	}
	if kind != types.BotKindAI {
		plan.candidate = handoffCandidate("insufficient_information", ReasonBotNoScript)
		return plan.traced(), nil
	}
	candidate, wait, err := ask(replyStyle{playbook: playbook, extra: before.instructions})
	if err != nil || wait {
		plan.candidate, plan.wait = candidate, wait
		return plan, err
	}
	// Rules on the customer's intent read the AI's candidate (owner decision B1); the intent label is kept.
	after := matchRules(playbook, facts, true, candidate.CustomerIntent)
	plan.rules = append(plan.rules, after.fired...)
	if ruled, id := firstTerminal(after.terminal, versions); ruled != nil {
		ruled.CustomerIntent, ruled.AIRunID = candidate.CustomerIntent, candidate.AIRunID
		candidate = ruled
		plan.rules = append(plan.rules, id)
	}
	return reviewed(candidate, before.review || after.review), nil
}

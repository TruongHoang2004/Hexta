// Package types holds the bot runtime's own domain values.
package types

import "strings"

// Bot decision modes and statuses relevant to the live tools.
const (
	BotDecisionAct     = "act"
	BotDecisionWaiting = "waiting"
)

// Live tool names (the AI service's tools.proto contract) a playbook can turn off.
const (
	BotToolSearchProducts = "search_products"
	BotToolGetStock       = "get_stock"
	BotToolOrderStatus    = "get_order_status"
)

// BotDecision is the part of a bot decision that owns an AI run which the tools need: the run's tenant, its
// conversation thread and the bot agent, all set by the runtime and never by the model.
type BotDecision struct {
	ID, TenantID, ThreadID, BotAgentID string
	Mode, Status                       string
}

// ToolPolicy is what a bot's published playbook says about live tools: which are turned off and which product
// categories the bot may speak about (knowledge tags; empty means the whole catalog).
type ToolPolicy struct {
	DisabledTools []string
	KnowledgeTags []string
}

// ToolDisabled reports whether the playbook turns the tool off. A nil policy (no published playbook) disables nothing.
func (p *ToolPolicy) ToolDisabled(tool string) bool {
	if p == nil {
		return false
	}
	for _, name := range p.DisabledTools {
		if strings.TrimSpace(name) == tool {
			return true
		}
	}
	return false
}

// KnowledgeTagKeys returns the distinct comparison keys of the knowledge tags, in order.
func (p *ToolPolicy) KnowledgeTagKeys() []string {
	if p == nil {
		return []string{}
	}
	return KnowledgeTagKeys(p.KnowledgeTags)
}

// KnowledgeTagKey is the comparison form of a tag (lower case, single spaces): "Áo  Khoác" and "áo khoác" are the
// same tag.
func KnowledgeTagKey(tag string) string {
	return strings.ToLower(strings.Join(strings.Fields(tag), " "))
}

// KnowledgeTagKeys returns the distinct keys of tags, in order.
func KnowledgeTagKeys(tags []string) []string {
	result, seen := []string{}, map[string]bool{}
	for _, tag := range tags {
		if key := KnowledgeTagKey(tag); key != "" && !seen[key] {
			seen[key] = true
			result = append(result, key)
		}
	}
	return result
}

package e2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

type proposal struct {
	ID string `json:"id"`
	// DraftMessageID is the draft holding the candidate; staff approve the draft, not the proposal.
	DraftMessageID string `json:"draft_message_id"`
	Status         string `json:"status"`
	Route          string `json:"route"`
	Source         string `json:"source"`
	Text           string `json:"text"`
	Reason         string `json:"reason"`
	Citations      []struct {
		SourceID string `json:"source_id"`
		Kind     string `json:"kind"`
		Label    string `json:"label"`
	} `json:"citations"`
}

type replyDetail struct {
	Conversation conversation `json:"conversation"`
	Proposals    []proposal   `json:"proposals"`
}

func (f fixture) replyDetail(t *testing.T, threadID string) replyDetail {
	t.Helper()
	var d replyDetail
	f.owner.call("GET", f.path("/conversations/"+threadID+"/messages?limit=100"), nil, &d, 200)
	return d
}

// routingAgent is an agent (EPIC-013 R4): kind bot (bot_id names its AI bot; team_id is its fallback team) or kind
// team (team_id is its team).
type routingAgent struct {
	ID                       string   `json:"id"`
	ConnectionIDs            []string `json:"connection_ids"`
	Kind                     string   `json:"kind"`
	Name                     string   `json:"name"`
	BotID                    *string  `json:"bot_id"`
	TeamID                   string   `json:"team_id"`
	Status                   string   `json:"status"`
	ReviewPolicy             string   `json:"review_policy"`
	SessionInactivityMinutes int      `json:"session_inactivity_minutes"`
	IsDefault                bool     `json:"is_default"`
}

type defaultBot struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	AgentID   string `json:"agent_id"`
	IsDefault bool   `json:"is_default"`
}

// botAgent returns the tenant's default AI bot and its bot agent (EPIC-013 R3: GET /bots and GET /agents).
func (f fixture) botAgent(t *testing.T) (defaultBot, routingAgent) {
	t.Helper()
	var bots struct {
		Items []defaultBot `json:"items"`
	}
	f.owner.call("GET", f.path("/bots"), nil, &bots, 200)
	var agents struct {
		Items []routingAgent `json:"items"`
	}
	f.owner.call("GET", f.path("/agents"), nil, &agents, 200)
	for _, bot := range bots.Items {
		if !bot.IsDefault {
			continue
		}
		for _, agent := range agents.Items {
			if agent.ID == bot.AgentID {
				return bot, agent
			}
		}
	}
	t.Fatalf("no default bot agent: %+v %+v", bots.Items, agents.Items)
	return defaultBot{}, routingAgent{}
}

// agents lists the tenant's agents.
func (f fixture) agents(t *testing.T) []routingAgent {
	t.Helper()
	var agents struct {
		Items []routingAgent `json:"items"`
	}
	f.owner.call("GET", f.path("/agents"), nil, &agents, 200)
	return agents.Items
}

// setBotMode expresses the former reply mode auto_send (or suggest) with agent settings (EPIC-013 R3): the default bot
// agent is enabled, without review for auto_send, and becomes the default agent (simulator conversations and new
// channels), and every channel already connected is pointed at it, since a connection keeps the agent it was given.
func (f fixture) setBotMode(t *testing.T, mode string) routingAgent {
	t.Helper()
	_, agent := f.botAgent(t)
	var out routingAgent
	f.owner.call("PUT", f.path("/agents/"+agent.ID), map[string]any{"name": agent.Name, "team_id": agent.TeamID, "enabled": true,
		"review_required": mode != "auto_send", "session_inactivity_minutes": agent.SessionInactivityMinutes, "is_default": true}, &out, 200)
	var agents struct {
		Items []routingAgent `json:"items"`
	}
	f.owner.call("GET", f.path("/agents"), nil, &agents, 200)
	for _, other := range agents.Items {
		if other.ID == agent.ID {
			continue
		}
		for _, connection := range other.ConnectionIDs {
			f.owner.call("PUT", f.path("/connections/"+connection+"/agent"), map[string]string{"agent_id": agent.ID}, nil, 200)
		}
	}
	return out
}

// TestBotRepliesThroughTheReplyRouter checks the automatic reply pipeline with the offline AI (fake provider, keyword
// router, hashing embeddings): a script answer is sent to the customer by itself in auto_send mode, a knowledge
// question becomes a cited draft that staff send (taking the conversation over), a request for a person leaves the
// conversation waiting for the team, and the owner can opt in to automatic AI answers.
func TestBotRepliesThroughTheReplyRouter(t *testing.T) {
	requireStack(t)
	f := newTenant(t)
	settings := f.setBotMode(t, "auto_send")
	if settings.Status != "active" || settings.ReviewPolicy != "none" || !settings.IsDefault {
		t.Fatalf("bot agent: %+v", settings)
	}

	var script struct {
		ID       string `json:"id"`
		Version  int64  `json:"version"`
		Versions []struct {
			ID string `json:"id"`
		} `json:"versions"`
	}
	answer := "Shop mở cửa từ 8h đến 22h mỗi ngày ạ."
	f.owner.call("POST", f.path("/scripts"), map[string]any{"name": "Giờ mở cửa", "triggers": []string{"giờ mở cửa", "mấy giờ mở cửa"}, "answer": answer}, &script, 201)
	f.owner.call("POST", f.path("/scripts/"+script.ID+"/activate"), map[string]any{"version_id": script.Versions[0].ID, "expected_version": script.Version}, nil, 200)

	var doc struct {
		ID string `json:"id"`
	}
	f.owner.call("POST", f.path("/knowledge-documents"), map[string]string{"title": "Chính sách đổi trả", "body": "Chính sách đổi trả: khách được đổi trả trong vòng 7 ngày kể từ khi nhận hàng, sản phẩm còn nguyên tem mác. Phí ship đổi trả do shop chịu nếu lỗi từ shop."}, &doc, 201)

	// The bot can only cite the document once the knowledge sync has embedded it.
	eventually(t, "knowledge document synced", 60*time.Second, func() bool {
		var docs struct {
			Items []struct {
				ID        string `json:"id"`
				SyncState string `json:"sync_state"`
			} `json:"items"`
		}
		f.owner.call("GET", f.path("/knowledge-documents"), nil, &docs, 200)
		for _, d := range docs.Items {
			if d.ID == doc.ID && d.SyncState == "done" {
				return true
			}
		}
		return false
	})
	evidence := map[string]any{}

	t.Run("script answer is auto-sent", func(t *testing.T) {
		f.owner.t = t
		customer := uniqDigits(9)
		customerSends(t, "telegram", f.botID, customer, "", "giờ mở cửa")
		var sent []mockMessage
		eventually(t, "auto-sent script answer", 60*time.Second, func() bool {
			sent = nil
			for _, m := range mockMessages(t, "telegram", f.botID, customer) {
				if m.Direction == "outbound" && m.Status == 200 {
					sent = append(sent, m)
				}
			}
			return len(sent) == 1
		})
		if sent[0].Text != answer {
			t.Fatalf("auto-sent text %q", sent[0].Text)
		}
		// The Desk lists only open proposals; the bot's message shows in the thread as sent by system:bot.
		conv := f.conversationFor(t, "telegram")
		var bot *message
		var actor string
		eventually(t, "bot message delivered", 30*time.Second, func() bool {
			var d struct {
				Messages []struct {
					message
					ActorID string `json:"actor_id"`
				} `json:"messages"`
			}
			f.owner.call("GET", f.path("/conversations/"+conv.Thread.ID+"/messages?limit=100"), nil, &d, 200)
			for i := range d.Messages {
				if m := d.Messages[i]; m.Direction == "outbound" && m.DeliveryStatus == "sent" {
					bot, actor = &d.Messages[i].message, m.ActorID
					return true
				}
			}
			return false
		})
		if actor != "system:bot" || bot.Body != answer {
			t.Fatalf("bot message: %s %+v", actor, bot)
		}
		evidence["script_auto_send"] = map[string]any{"customer_message": "giờ mở cửa", "provider_received": sent[0].Text, "desk_actor": actor, "delivery_status": bot.DeliveryStatus}
	})

	t.Run("knowledge answer waits for staff with citations", func(t *testing.T) {
		f.owner.t = t
		customer := uniqDigits(16)
		customerSends(t, "facebook", f.pageID, customer, "", "Chính sách đổi trả của shop thế nào vậy?")
		conv := f.conversationFor(t, "facebook")
		var d replyDetail
		eventually(t, "cited answer proposal", 90*time.Second, func() bool {
			d = f.replyDetail(t, conv.Thread.ID)
			return len(d.Proposals) > 0 && d.Proposals[0].Status == "pending"
		}, func() string { raw, _ := json.Marshal(d); return string(raw) })
		p := d.Proposals[0]
		if p.Route != "answer" || p.Source != "ai" || len(p.Citations) == 0 || !strings.Contains(p.Text, "7 ngày") {
			raw, _ := json.Marshal(p)
			t.Fatalf("proposal: %s", raw)
		}
		for _, m := range mockMessages(t, "facebook", f.pageID, customer) {
			if m.Direction == "outbound" {
				t.Fatalf("an AI-written answer must not be sent before review: %+v", m)
			}
		}
		// Staff review: send the draft unchanged. Approving the bot's draft takes the conversation over (E4): the
		// answer is the first message of the owner's new session.
		var approval struct {
			Message      message      `json:"message"`
			Conversation conversation `json:"conversation"`
		}
		f.owner.call("POST", f.path("/drafts/"+p.DraftMessageID+"/approve"), map[string]any{"expected_turn_version": d.Conversation.Turn.Version, "client_message_id": uuid.NewString()}, &approval, 200)
		if approval.Message.Body != p.Text || approval.Conversation.Thread.State != "member" || approval.Conversation.Turn == nil ||
			approval.Conversation.Turn.HandlerKind != "member" || approval.Conversation.Turn.ID == d.Conversation.Turn.ID {
			t.Fatalf("approve: %+v", approval)
		}
		var sent []mockMessage
		eventually(t, "reviewed answer delivered", 60*time.Second, func() bool {
			sent = nil
			for _, m := range mockMessages(t, "facebook", f.pageID, customer) {
				if m.Direction == "outbound" && m.Status == 200 {
					sent = append(sent, m)
				}
			}
			return len(sent) == 1
		})
		evidence["knowledge_answer_review"] = map[string]any{"customer_message": "Chính sách đổi trả của shop thế nào vậy?", "draft": p.Text, "citations": p.Citations, "provider_received": sent[0].Text}
	})

	t.Run("request for a person hands off", func(t *testing.T) {
		f.owner.t = t
		customer := uniqDigits(9)
		customerSends(t, "telegram", f.botID, customer, "", "cho mình gặp nhân viên với")
		// The bot hands over: its session closes (handed_off) and the conversation waits for the team with the reason
		// (EPIC-013 R4).
		var d replyDetail
		eventually(t, "handoff", 60*time.Second, func() bool {
			var page struct {
				Items []conversation `json:"items"`
			}
			f.owner.call("GET", f.path("/conversations?limit=100"), nil, &page, 200)
			for _, c := range page.Items {
				if strings.HasPrefix(c.Thread.ExternalKey, "telegram:") {
					d = f.replyDetail(t, c.Thread.ID)
					if d.Conversation.Thread.State == "waiting" && d.Conversation.Thread.WaitingReason == "customer_requested_staff" {
						return true
					}
				}
			}
			return false
		}, func() string { raw, _ := json.Marshal(d); return string(raw) })
		if turn := d.Conversation.Turn; turn == nil || turn.HandlerKind != "bot" || turn.CloseCause != "handed_off" || turn.HandoffReason != "customer_requested_staff" {
			t.Fatalf("the bot's session closes with the handover: %+v", turn)
		}
		evidence["handoff"] = map[string]any{"customer_message": "cho mình gặp nhân viên với", "waiting_reason": d.Conversation.Thread.WaitingReason, "state": d.Conversation.Thread.State}
	})

	// The review bar for auto-sending AI answers was removed by the owner decision of 2026-12-06 (PR #216): in auto_send
	// mode the bot sends every real candidate, so opting in is accepted immediately.
	t.Run("auto-send opt-in is accepted without a review bar", func(t *testing.T) {
		f.owner.t = t
		bot, _ := f.botAgent(t)
		status, raw := f.owner.do("PUT", f.path("/bots/"+bot.ID), map[string]any{"name": bot.Name, "enabled": true, "review_required": false, "auto_send_answers": true})
		if status != 200 {
			t.Fatalf("opt-in without a review bar: %d %s", status, raw)
		}
		evidence["auto_answer_opt_in"] = map[string]any{"status": status}
	})
	record("bot_replies", evidence)
}

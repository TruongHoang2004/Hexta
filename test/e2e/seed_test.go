package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestSeedEvidenceTenant prepares one tenant with every flow the evidence screenshots show: customer media and
// avatars on both platforms, a staff media send, a provider refusal, a script auto-reply, a cited AI draft and a
// handoff. It writes the local test owner's sign-in and the conversation ids to HEXTA_EVIDENCE_DIR/seed.json.
// Opt-in (HEXTA_EVIDENCE_SEED=1); it never runs in CI.
func TestSeedEvidenceTenant(t *testing.T) {
	requireStack(t)
	dir := os.Getenv("HEXTA_EVIDENCE_DIR")
	if os.Getenv("HEXTA_EVIDENCE_SEED") != "1" || dir == "" {
		t.Skip("set HEXTA_EVIDENCE_SEED=1 and HEXTA_EVIDENCE_DIR")
	}
	f := newTenant(t)
	seed := map[string]any{"api": apiURL, "web": webURL, "email": f.owner.email,
		"password": testPassword, "tenant_id": f.tenantID, "bot_id": f.botID, "page_id": f.pageID}
	threads := map[string]string{}

	// Reply mode and knowledge first, so the bot handles the AI conversations below.
	f.setReplyMode(t, "auto_send")
	var script struct {
		ID       string `json:"id"`
		Version  int64  `json:"version"`
		Versions []struct {
			ID string `json:"id"`
		} `json:"versions"`
	}
	f.owner.call("POST", f.path("/scripts"), map[string]any{"name": "Giờ mở cửa", "triggers": []string{"giờ mở cửa"}, "answer": "Shop mở cửa từ 8h đến 22h mỗi ngày ạ."}, &script, 201)
	f.owner.call("POST", f.path("/scripts/"+script.ID+"/activate"), map[string]any{"version_id": script.Versions[0].ID, "expected_version": script.Version}, nil, 200)
	f.owner.call("POST", f.path("/knowledge-documents"), map[string]string{"title": "Chính sách đổi trả", "body": "Chính sách đổi trả: khách được đổi trả trong vòng 7 ngày kể từ khi nhận hàng, sản phẩm còn nguyên tem mác. Phí ship đổi trả do shop chịu nếu lỗi từ shop."}, nil, 201)
	time.Sleep(3 * time.Second) // knowledge sync

	// 1. Telegram customer sends a photo, a video and a PDF (bot on: media go to staff).
	tg := uniqDigits(9)
	for _, m := range []string{"image", "video", "file"} {
		customerSends(t, "telegram", f.botID, tg, m, "")
	}
	threads["telegram_media"] = f.conversationFor(t, "telegram").Thread.ID

	// 2. Facebook customer asks for pictures; staff claims and sends a photo, a video and the price list.
	fb := uniqDigits(16)
	customerSends(t, "facebook", f.pageID, fb, "", "Shop gửi mình ảnh thật, video và bảng giá với ạ")
	conv := f.conversationFor(t, "facebook")
	threads["facebook_staff_media"] = conv.Thread.ID
	eventually(t, "handoff of the media request", 30*time.Second, func() bool {
		c := f.conversationFor(t, "facebook")
		return c.Turn != nil && c.Turn.HandlingState != "BOT_ACTIVE"
	})
	conv = f.conversationFor(t, "facebook")
	f.claim(t, conv.Turn.ID, conv.Turn.Version)
	conv = f.conversationFor(t, "facebook")
	var ids []string
	for _, file := range []struct{ name, ct string }{{"photo.jpg", "image/jpeg"}, {"clip.mp4", "video/mp4"}, {"pricelist.pdf", "application/pdf"}} {
		ids = append(ids, upload(t, f, conv.Turn.ID, file.name, file.ct, fixtureFile(t, file.name)))
	}
	send(t, f, "facebook", "Dạ shop gửi bạn ảnh thật, video và bảng giá ạ", ids)
	// Wait until the provider received all four parts before any fault is switched on below.
	eventually(t, "staff media delivered", 60*time.Second, func() bool {
		sent := 0
		for _, m := range mockMessages(t, "facebook", f.pageID, fb) {
			if m.Direction == "outbound" && m.Status == 200 {
				sent++
			}
		}
		return sent == 4
	})

	// 3. Script auto-reply, cited AI draft and handoff (separate Telegram customers).
	customerSends(t, "telegram", f.botID, uniqDigits(9), "", "giờ mở cửa")
	customerSends(t, "telegram", f.botID, uniqDigits(9), "", "Chính sách đổi trả của shop thế nào vậy?")
	customerSends(t, "telegram", f.botID, uniqDigits(9), "", "cho mình gặp nhân viên với")
	time.Sleep(8 * time.Second)

	// 4. A provider refusal of an attachment (mock fault), on a second Facebook customer.
	setFaults(t, map[string]any{"error_rate": 1, "error_kind": "media_rejected"})
	fb2 := uniqDigits(16)
	customerSends(t, "facebook", f.pageID, fb2, "", "Gửi mình ảnh mẫu khác nhé")
	time.Sleep(3 * time.Second)
	var page struct {
		Items []conversation `json:"items"`
	}
	f.owner.call("GET", f.path("/conversations?limit=100"), nil, &page, 200)
	for _, c := range page.Items {
		if c.Thread.ID != threads["facebook_staff_media"] && c.Turn != nil && len(c.Thread.ExternalKey) > 9 && c.Thread.ExternalKey[:9] == "facebook:" {
			threads["facebook_rejected"] = c.Thread.ID
		}
	}
	turn := claimThread(t, f, threads["facebook_rejected"])
	id := upload(t, f, turn, "photo.jpg", "image/jpeg", fixtureFile(t, "photo.jpg"))
	sendOn(t, f, threads["facebook_rejected"], []string{id})
	time.Sleep(5 * time.Second)
	setFaults(t, map[string]any{})
	seed["threads"] = threads
	data, _ := json.MarshalIndent(seed, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "seed.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

type turnState struct {
	ID            string `json:"id"`
	Version       int64  `json:"version"`
	HandlingState string `json:"handling_state"`
}

func currentTurn(t *testing.T, f fixture, thread string) turnState {
	var d struct {
		Conversation struct {
			Turn turnState `json:"turn"`
		} `json:"conversation"`
	}
	f.owner.call("GET", f.path("/conversations/"+thread+"/messages?limit=100"), nil, &d, 200)
	return d.Conversation.Turn
}

// actionAttempts bounds the retries of an agent action after a turn version conflict.
const actionAttempts = 20

// claimThread takes the thread's turn as the workspace owner and returns the turn id. The legacy claim and handoff
// routes were removed (agent conversation migration P9): a turn the bot or the team queue holds is claimed in one
// step by transferring it to the owner's own human agent. A turn version conflict is retried with a fresh read; any
// other status fails the test.
func claimThread(t *testing.T, f fixture, thread string) string {
	t.Helper()
	agent := f.ownerAgentID(t)
	for attempt := 1; ; attempt++ {
		turn := currentTurn(t, f, thread)
		if turn.ID == "" {
			t.Fatalf("claim %s: the conversation has no turn", thread)
		}
		if turn.HandlingState == "STAFF_ACTIVE" {
			return turn.ID
		}
		status, raw := f.owner.do("POST", f.path("/turns/"+turn.ID+"/actions/transfer"), map[string]any{"expected_turn_version": turn.Version, "to_agent_id": agent})
		if status/100 == 2 {
			return turn.ID
		}
		if !versionConflict(status, raw) || attempt == actionAttempts {
			t.Fatalf("claim %s: %d %s", thread, status, raw)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// sendOn sends the attachments as the workspace owner through the agent action send (the legacy turn message route
// was removed in agent conversation migration P9). Every attempt carries the same client_message_id, so a retry
// after a turn version conflict cannot send twice; any other status fails the test.
func sendOn(t *testing.T, f fixture, thread string, attachments []string) {
	t.Helper()
	client := uuid.NewString()
	for attempt := 1; ; attempt++ {
		turn := currentTurn(t, f, thread)
		status, raw := f.owner.do("POST", f.path("/turns/"+turn.ID+"/actions/send"), map[string]any{"client_message_id": client, "attachments": attachments, "expected_turn_version": turn.Version})
		if status/100 == 2 {
			return
		}
		if !versionConflict(status, raw) || attempt == actionAttempts {
			t.Fatalf("send on %s: %d %s", thread, status, raw)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

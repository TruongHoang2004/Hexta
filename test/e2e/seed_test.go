package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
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

	// The bot agent and knowledge first, so the bot handles the AI conversations below.
	f.setBotMode(t, "auto_send")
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
	// The bot hands the media request over: the conversation waits for the team (EPIC-013 R4).
	eventually(t, "handoff of the media request", 30*time.Second, func() bool {
		return f.detail(t, conv.Thread.ID).Conversation.Thread.State == "waiting"
	})
	conv = f.claim(t, conv.Thread.ID)
	var ids []string
	for _, file := range []struct{ name, ct string }{{"photo.jpg", "image/jpeg"}, {"clip.mp4", "video/mp4"}, {"pricelist.pdf", "application/pdf"}} {
		ids = append(ids, upload(t, f, conv.Turn.ID, file.name, file.ct, fixtureFile(t, file.name)))
	}
	f.sendOn(t, conv.Thread.ID, "Dạ shop gửi bạn ảnh thật, video và bảng giá ạ", ids)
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
		if c.Thread.ID != threads["facebook_staff_media"] && c.Thread.State != "idle" && len(c.Thread.ExternalKey) > 9 && c.Thread.ExternalKey[:9] == "facebook:" {
			threads["facebook_rejected"] = c.Thread.ID
		}
	}
	// The claim takes the conversation from the bot or from the team's waiting list alike.
	rejected := f.claim(t, threads["facebook_rejected"])
	id := upload(t, f, rejected.Turn.ID, "photo.jpg", "image/jpeg", fixtureFile(t, "photo.jpg"))
	f.sendOn(t, threads["facebook_rejected"], "", []string{id})
	time.Sleep(5 * time.Second)
	setFaults(t, map[string]any{})
	seed["threads"] = threads
	data, _ := json.MarshalIndent(seed, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "seed.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

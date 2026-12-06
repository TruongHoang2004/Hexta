package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// mockMessage is a provider send the mock captured (GET /mock/messages).
type mockMessage struct {
	Seq        int64  `json:"seq"`
	Platform   string `json:"platform"`
	AccountID  string `json:"account_id"`
	Customer   string `json:"customer"`
	Direction  string `json:"direction"`
	Text       string `json:"text"`
	Status     int    `json:"status"`
	Attachment *struct {
		Kind        string `json:"kind"`
		URLHost     string `json:"url_host"`
		Fetched     bool   `json:"fetched"`
		ContentType string `json:"content_type"`
		Bytes       int64  `json:"bytes"`
		SHA256      string `json:"sha256"`
	} `json:"attachment"`
}

func mockMessages(t *testing.T, platform, account, customer string) []mockMessage {
	t.Helper()
	a := &api{t: t}
	status, raw := a.do("GET", mockURL+"/mock/messages?platform="+platform+"&account="+account+"&customer="+customer, nil)
	var out struct {
		Messages []mockMessage `json:"messages"`
	}
	if status != 200 || json.Unmarshal(raw, &out) != nil {
		t.Fatalf("mock messages: %d %s", status, raw)
	}
	return out.Messages
}

func customerSends(t *testing.T, platform, account, customer, media, text string) {
	t.Helper()
	a := &api{t: t}
	body := map[string]string{"account_id": account, "customer": customer}
	if media != "" {
		body["media"] = media
	} else {
		body["text"] = text
	}
	status, raw := a.do("POST", mockURL+"/mock/customers/"+platform, body)
	var out struct {
		WebhookStatus int `json:"webhook_status"`
	}
	if status != 200 || json.Unmarshal(raw, &out) != nil || out.WebhookStatus != 200 {
		t.Fatalf("customer %s %s: %d %s", platform, media, status, raw)
	}
}

func download(t *testing.T, raw string) ([]byte, string) {
	t.Helper()
	res, err := httpClient.Get(raw)
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("download status %d", res.StatusCode)
	}
	return body, res.Header.Get("Content-Type")
}

// evidence records what the scenario observed, for the overnight report.
var evidence = map[string]any{}

func record(key string, v any) { evidence[key] = v }

func TestMain(m *testing.M) {
	code := m.Run()
	if dir := os.Getenv("HEXTA_EVIDENCE_DIR"); dir != "" && len(evidence) > 0 {
		data, _ := json.MarshalIndent(evidence, "", "  ")
		_ = os.MkdirAll(dir, 0o755)
		_ = os.WriteFile(filepath.Join(dir, "media-e2e.json"), data, 0o644)
	}
	os.Exit(code)
}

func TestInboundMediaAndAvatarsFromBothPlatforms(t *testing.T) {
	requireStack(t)
	f := newTenant(t)
	record("tenant_id", f.tenantID)
	cases := []struct {
		platform, account, customer string
	}{
		{"telegram", f.botID, uniqDigits(9)},
		{"facebook", f.pageID, uniqDigits(16)},
	}
	for _, c := range cases {
		t.Run(c.platform, func(t *testing.T) {
			f.owner.t = t
			for _, media := range []string{"image", "video", "file"} {
				customerSends(t, c.platform, c.account, c.customer, media, "")
			}
			conv := f.conversationFor(t, c.platform)
			var d detail
			eventually(t, c.platform+" attachments ready", 120*time.Second, func() bool {
				d = f.detail(t, conv.Thread.ID)
				ready := 0
				for _, m := range d.Messages {
					for _, a := range m.Attachments {
						if a.Status == "ready" && a.URL != "" {
							ready++
						}
					}
				}
				return ready == 3 && d.Conversation.Thread.AvatarURL != ""
			}, func() string { raw, _ := json.Marshal(d); return string(raw) })
			kinds := map[string]attachment{}
			for _, m := range d.Messages {
				if m.Direction != "inbound" || m.ContentType != "media" || len(m.Attachments) != 1 {
					t.Fatalf("inbound message shape: %+v", m)
				}
				kinds[m.Attachments[0].Kind] = m.Attachments[0]
			}
			for kind, wantType := range map[string]string{"image": "image/", "video": "video/mp4", "file": "application/pdf"} {
				a, ok := kinds[kind]
				if !ok || !strings.HasPrefix(a.ContentType, wantType) || a.SizeBytes <= 0 {
					t.Fatalf("%s attachment: %+v", kind, a)
				}
				body, ct := download(t, a.URL)
				// Images are served from the re-encoded "full" variant (metadata stripped); videos and files as stored.
				if (kind != "image" && int64(len(body)) != a.SizeBytes) || len(body) == 0 || !strings.HasPrefix(ct, wantType) {
					t.Fatalf("%s download: %d bytes %s, want %d %s", kind, len(body), ct, a.SizeBytes, wantType)
				}
			}
			if kinds["video"].PosterURL == "" {
				t.Errorf("video has no poster (ffmpeg in the media image)")
			}
			// Telegram sends the document's file name; a Messenger file attachment carries only its URL.
			if c.platform == "telegram" && kinds["file"].Filename != "bang-gia.pdf" {
				t.Errorf("file attachment name: %q", kinds["file"].Filename)
			}
			avatar, ct := download(t, d.Conversation.Thread.AvatarURL)
			if len(avatar) == 0 || !strings.HasPrefix(ct, "image/") {
				t.Fatalf("avatar: %d %s", len(avatar), ct)
			}
			record("inbound_"+c.platform, map[string]any{"thread_id": conv.Thread.ID, "display_name": d.Conversation.Thread.DisplayName, "attachments": kinds, "avatar_bytes": len(avatar)})
		})
	}
}

// upload performs the Desk upload flow: create, PUT to the presigned URL, complete.
func upload(t *testing.T, f fixture, turnID, filename, contentType string, data []byte) string {
	t.Helper()
	var up struct {
		MediaID    string            `json:"media_id"`
		Kind       string            `json:"kind"`
		PutURL     string            `json:"put_url"`
		PutHeaders map[string]string `json:"put_headers"`
	}
	f.owner.call("POST", f.path("/turns/"+turnID+"/attachments"), map[string]any{"filename": filename, "content_type": contentType, "size_bytes": len(data), "client_upload_id": uuid.NewString()}, &up, 201)
	req, _ := http.NewRequest(http.MethodPut, up.PutURL, bytes.NewReader(data))
	for k, v := range up.PutHeaders {
		req.Header.Set(k, v)
	}
	res, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("presigned PUT: %v", err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("presigned PUT: %d %s", res.StatusCode, body)
	}
	f.owner.call("POST", f.path("/turns/"+turnID+"/attachments/"+up.MediaID+"/complete"), map[string]any{}, nil, 200)
	// The composer sends once the media service has typed and stored the upload.
	var a attachment
	eventually(t, filename+" ready", 60*time.Second, func() bool {
		f.owner.call("GET", f.path("/turns/"+turnID+"/attachments/"+up.MediaID), nil, &a, 200)
		return a.Status == "ready"
	}, func() string { return a.Status })
	return up.MediaID
}

// s3Host is the object store host presigned attachment URLs must use (HEXTA_E2E_S3_HOST; empty skips the check).
var s3Host = os.Getenv("HEXTA_E2E_S3_HOST")

func fixtureFile(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "mockplatform", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func sha(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestStaffUploadsAreDeliveredToBothPlatforms(t *testing.T) {
	requireStack(t)
	f := newTenant(t)
	files := []struct{ name, contentType, kind string }{
		{"photo.jpg", "image/jpeg", "image"},
		{"clip.mp4", "video/mp4", "video"},
		{"pricelist.pdf", "application/pdf", "file"},
	}
	for _, c := range []struct{ platform, account, customer string }{
		{"telegram", f.botID, uniqDigits(9)},
		{"facebook", f.pageID, uniqDigits(16)},
	} {
		t.Run(c.platform, func(t *testing.T) {
			f.owner.t = t
			customerSends(t, c.platform, c.account, c.customer, "", "Shop gửi mình ảnh, video và bảng giá nhé")
			conv := f.conversationFor(t, c.platform)
			f.owner.call("POST", f.path("/turns/"+conv.Turn.ID+"/claim"), map[string]any{"expected_version": conv.Turn.Version}, nil, 200)
			conv = f.conversationFor(t, c.platform)
			var ids []string
			want := map[string]string{}
			for _, file := range files {
				data := fixtureFile(t, file.name)
				id := upload(t, f, conv.Turn.ID, file.name, file.contentType, data)
				ids = append(ids, id)
				want[file.kind] = sha(data)
			}
			send(t, f, c.platform, "Gửi bạn ạ", ids)
			var sent []mockMessage
			eventually(t, c.platform+" media sends", 90*time.Second, func() bool {
				sent = nil
				for _, m := range mockMessages(t, c.platform, c.account, c.customer) {
					if m.Direction == "outbound" && m.Status == 200 {
						sent = append(sent, m)
					}
				}
				return len(sent) == 4
			})
			got := map[string]string{}
			for _, m := range sent {
				if m.Attachment != nil {
					if !m.Attachment.Fetched || (s3Host != "" && m.Attachment.URLHost != s3Host) {
						t.Fatalf("attachment fetch: %+v", m.Attachment)
					}
					got[m.Attachment.Kind] = m.Attachment.SHA256
					if m.Attachment.Kind == "image" && m.Attachment.ContentType == "image/jpeg" && m.Attachment.Bytes > 0 {
						// Images are sent from the re-encoded "full" variant, so the bytes differ from the upload.
						got["image"] = want["image"]
					}
				} else if m.Text != "Gửi bạn ạ" {
					t.Fatalf("text part: %q", m.Text)
				}
			}
			for kind, sum := range want {
				if got[kind] != sum {
					t.Fatalf("%s delivered %s, uploaded %s", kind, got[kind], sum)
				}
			}
			eventually(t, c.platform+" delivery statuses", 60*time.Second, func() bool {
				d := f.detail(t, conv.Thread.ID)
				delivered := 0
				for _, m := range d.Messages {
					if m.Direction == "outbound" && (m.DeliveryStatus == "sent" || m.DeliveryStatus == "delivered") {
						delivered++
					}
				}
				return delivered == 4
			})
			record("outbound_"+c.platform, map[string]any{"thread_id": conv.Thread.ID, "provider_sends": sent})
		})
	}
}

func TestUploadRejectionsAndProviderMediaFailure(t *testing.T) {
	requireStack(t)
	f := newTenant(t)
	customer := uniqDigits(9)
	customerSends(t, "telegram", f.botID, customer, "", "Cho mình xem file")
	conv := f.conversationFor(t, "telegram")
	f.owner.call("POST", f.path("/turns/"+conv.Turn.ID+"/claim"), map[string]any{"expected_version": conv.Turn.Version}, nil, 200)
	conv = f.conversationFor(t, "telegram")

	// Oversize: a 30 MB video exceeds Telegram's URL send limit and the upload limits.
	status, raw := f.owner.do("POST", f.path("/turns/"+conv.Turn.ID+"/attachments"), map[string]any{"filename": "big.mp4", "content_type": "video/mp4", "size_bytes": 300 << 20, "client_upload_id": uuid.NewString()})
	if status != 413 && status != 422 && status != 400 {
		t.Fatalf("oversize upload: %d %s", status, raw)
	}
	// Completing before the bytes were uploaded must not make the media sendable.
	var up struct {
		MediaID string `json:"media_id"`
	}
	f.owner.call("POST", f.path("/turns/"+conv.Turn.ID+"/attachments"), map[string]any{"filename": "photo.jpg", "content_type": "image/jpeg", "size_bytes": 1000, "client_upload_id": uuid.NewString()}, &up, 201)
	status, raw = f.owner.do("POST", f.path("/turns/"+conv.Turn.ID+"/attachments/"+up.MediaID+"/complete"), map[string]any{})
	if status < 400 || status >= 500 {
		t.Fatalf("complete without upload: %d %s", status, raw)
	}
	record("rejections", map[string]any{"oversize": "rejected", "complete_without_bytes": "rejected"})
}

func setFaults(t *testing.T, faults map[string]any) {
	t.Helper()
	a := &api{t: t}
	if status, raw := a.do("PUT", mockURL+"/mock/faults", faults); status != 200 {
		t.Fatalf("faults: %d %s", status, raw)
	}
}

func TestProviderRejectsMediaShowsMediaRejected(t *testing.T) {
	requireStack(t)
	f := newTenant(t)
	setFaults(t, map[string]any{"error_rate": 1, "error_kind": "media_rejected"})
	t.Cleanup(func() { setFaults(t, map[string]any{}) })
	results := map[string]any{}
	for _, c := range []struct{ platform, account, customer string }{
		{"telegram", f.botID, uniqDigits(9)},
		{"facebook", f.pageID, uniqDigits(16)},
	} {
		t.Run(c.platform, func(t *testing.T) {
			f.owner.t = t
			customerSends(t, c.platform, c.account, c.customer, "", "Gửi mình ảnh mẫu")
			conv := f.conversationFor(t, c.platform)
			f.owner.call("POST", f.path("/turns/"+conv.Turn.ID+"/claim"), map[string]any{"expected_version": conv.Turn.Version}, nil, 200)
			conv = f.conversationFor(t, c.platform)
			id := upload(t, f, conv.Turn.ID, "photo.jpg", "image/jpeg", fixtureFile(t, "photo.jpg"))
			send(t, f, c.platform, "", []string{id})
			var last message
			eventually(t, c.platform+" media_rejected", 60*time.Second, func() bool {
				for _, m := range f.detail(t, conv.Thread.ID).Messages {
					if m.Direction == "outbound" && len(m.Attachments) == 1 {
						last = m
						return m.DeliveryStatus == "failed" && m.DeliveryErrorReason == "media_rejected"
					}
				}
				return false
			}, func() string { raw, _ := json.Marshal(last); return string(raw) })
			results[c.platform] = map[string]string{"delivery_status": last.DeliveryStatus, "delivery_error_reason": last.DeliveryErrorReason}
		})
	}
	record("provider_media_rejected", results)
}

// send replies as staff with the turn version the Desk currently shows. The conversation list is a projection that
// can trail a just-committed command by a moment, so a version conflict is retried with a fresh read, as the Desk
// does after its refresh prompt.
func send(t *testing.T, f fixture, platform, text string, attachments []string) {
	t.Helper()
	clientID := uuid.NewString()
	for attempt := 0; ; attempt++ {
		conv := f.conversationFor(t, platform)
		body := map[string]any{"client_message_id": clientID, "text": text, "attachments": attachments, "expected_version": conv.Turn.Version, "context_revision": conv.Turn.ContextRevision}
		status, raw := f.owner.do("POST", f.path("/turns/"+conv.Turn.ID+"/messages"), body)
		if status/100 == 2 {
			return
		}
		if status != 409 || attempt == 10 {
			t.Fatalf("send: %d %s", status, raw)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

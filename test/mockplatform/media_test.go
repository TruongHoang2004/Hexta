package mockplatform

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func mediaSetup(t *testing.T) (*httptest.Server, *connectorStub, *httptest.Server) {
	t.Helper()
	stub := &connectorStub{status: http.StatusOK}
	connector := httptest.NewServer(stub)
	t.Cleanup(connector.Close)
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bucket/object" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(fixtureBytes(fixturePhoto))
	}))
	t.Cleanup(storage.Close)
	srv := New(Config{AppID: "mock-app", AppSecret: testSecret, ConnectorURL: connector.URL, Pages: 1, MediaURL: "https://mockplatform:8443"})
	mock := httptest.NewServer(srv.Handler())
	t.Cleanup(mock.Close)
	return mock, stub, storage
}

func get(t *testing.T, target, token string) (int, []byte, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, target, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, body, res.Header.Get("Content-Type")
}

func TestTelegramFilesProfilePhotosAndMediaSends(t *testing.T) {
	mock, _, storage := mediaSetup(t)
	for _, f := range []fixture{fixturePhoto, fixtureVideo, fixtureFile} {
		var out struct {
			OK     bool `json:"ok"`
			Result struct {
				FilePath string `json:"file_path"`
				FileSize int    `json:"file_size"`
			} `json:"result"`
		}
		if status := call(t, "POST", mock.URL+"/bot"+testToken+"/getFile", "", map[string]string{"file_id": f.FileID}, &out); status != 200 || out.Result.FilePath != f.Path {
			t.Fatalf("getFile %s: %d %+v", f.FileID, status, out)
		}
		status, body, ct := get(t, mock.URL+"/file/bot"+testToken+"/"+out.Result.FilePath, "")
		if status != 200 || ct != f.ContentType || !bytes.Equal(body, fixtureBytes(f)) || out.Result.FileSize != len(body) {
			t.Fatalf("download %s: %d %s %d", f.Path, status, ct, len(body))
		}
	}
	if status, _, _ := get(t, mock.URL+"/file/bot"+testToken+"/../server.go", ""); status != 404 {
		t.Fatalf("unknown path: %d", status)
	}
	if status, _, _ := get(t, mock.URL+"/file/botnot-a-token/photos/photo.jpg", ""); status != 404 {
		t.Fatalf("bad token: %d", status)
	}
	if status := call(t, "POST", mock.URL+"/bot"+testToken+"/getFile", "", map[string]string{"file_id": "nope"}, nil); status != 400 {
		t.Fatalf("unknown file id: %d", status)
	}
	var photos struct {
		Result struct {
			Photos [][]struct {
				FileID string `json:"file_id"`
			} `json:"photos"`
		} `json:"result"`
	}
	if status := call(t, "POST", mock.URL+"/bot"+testToken+"/getUserProfilePhotos", "", map[string]int{"user_id": 9001, "limit": 1}, &photos); status != 200 || photos.Result.Photos[0][0].FileID != fixtureAvatar.FileID {
		t.Fatalf("profile photos: %d %+v", status, photos)
	}

	if status := call(t, "POST", mock.URL+"/bot"+testToken+"/sendPhoto", "", map[string]string{"chat_id": "9001", "photo": storage.URL + "/bucket/object"}, nil); status != 200 {
		t.Fatalf("sendPhoto: %d", status)
	}
	var rejected struct {
		Description string `json:"description"`
	}
	if status := call(t, "POST", mock.URL+"/bot"+testToken+"/sendDocument", "", map[string]string{"chat_id": "9001", "document": storage.URL + "/expired"}, &rejected); status != 400 || !strings.Contains(strings.ToLower(rejected.Description), "failed to get http url content") {
		t.Fatalf("unreachable document: %d %+v", status, rejected)
	}
	if status := call(t, "POST", mock.URL+"/bot"+testToken+"/sendVideo", "", map[string]string{"chat_id": "9001"}, nil); status != 400 {
		t.Fatalf("missing video: %d", status)
	}
	var list struct {
		Messages []Message `json:"messages"`
	}
	call(t, "GET", mock.URL+"/mock/messages?platform=telegram", "", nil, &list)
	if len(list.Messages) != 2 {
		t.Fatalf("messages: %+v", list.Messages)
	}
	ok, bad := list.Messages[0], list.Messages[1]
	if ok.Status != 200 || ok.Attachment == nil || !ok.Attachment.Fetched || ok.Attachment.Kind != MediaImage || ok.Attachment.Bytes != int64(len(fixtureBytes(fixturePhoto))) || ok.Attachment.ContentType != "image/jpeg" || len(ok.Attachment.SHA256) != 64 {
		t.Fatalf("sent photo: %+v %+v", ok, ok.Attachment)
	}
	if bad.Status != 400 || bad.Attachment == nil || bad.Attachment.Fetched || bad.Attachment.FetchStatus != 404 {
		t.Fatalf("rejected document: %+v %+v", bad, bad.Attachment)
	}
	raw, _ := json.Marshal(list)
	if strings.Contains(string(raw), "/bucket/object") {
		t.Fatal("captured messages must not keep the presigned URL")
	}
}

func TestTelegramCustomerMediaUpdates(t *testing.T) {
	mock, stub, _ := mediaSetup(t)
	webhook := stubURL(t, stub) + "/webhooks/telegram/11111111-1111-1111-1111-111111111111"
	if status := call(t, "POST", mock.URL+"/bot"+testToken+"/setWebhook", "", map[string]any{"url": webhook, "secret_token": "fixture-secret"}, nil); status != 200 {
		t.Fatalf("setWebhook: %d", status)
	}
	for _, media := range []string{MediaImage, MediaVideo, MediaFile} {
		if status := call(t, "POST", mock.URL+"/mock/customers/telegram", "", map[string]string{"account_id": "4242", "customer": "9001", "media": media}, nil); status != 200 {
			t.Fatalf("%s: %d", media, status)
		}
	}
	if status := call(t, "POST", mock.URL+"/mock/customers/telegram", "", map[string]string{"account_id": "4242", "customer": "9001", "media": "sticker"}, nil); status != 400 {
		t.Fatalf("unknown media: %d", status)
	}
	got := stub.deliveries()
	if len(got) != 3 {
		t.Fatalf("deliveries: %d", len(got))
	}
	var photo, video, document struct {
		Message struct {
			Photo []struct {
				FileID string `json:"file_id"`
			} `json:"photo"`
			Video struct {
				FileID string `json:"file_id"`
			} `json:"video"`
			Document struct {
				FileID   string `json:"file_id"`
				FileName string `json:"file_name"`
			} `json:"document"`
		} `json:"message"`
	}
	_ = json.Unmarshal(got[0].body, &photo)
	_ = json.Unmarshal(got[1].body, &video)
	_ = json.Unmarshal(got[2].body, &document)
	if len(photo.Message.Photo) != 2 || photo.Message.Photo[1].FileID != fixturePhoto.FileID || video.Message.Video.FileID != fixtureVideo.FileID || document.Message.Document.FileID != fixtureFile.FileID || document.Message.Document.FileName != "bang-gia.pdf" {
		t.Fatalf("updates: %s | %s | %s", got[0].body, got[1].body, got[2].body)
	}
}

func TestFacebookMediaWebhooksProfileAndAttachmentSends(t *testing.T) {
	mock, stub, storage := mediaSetup(t)
	pageID := PageID(1)
	token := New(Config{AppSecret: testSecret}).derive("page:" + pageID)
	if status := call(t, "POST", mock.URL+"/v21.0/"+pageID+"/subscribed_apps", token, nil, nil); status != 200 {
		t.Fatalf("subscribe: %d", status)
	}
	if status := call(t, "POST", mock.URL+"/mock/customers/facebook", "", map[string]string{"account_id": pageID, "customer": "77001234", "media": MediaVideo}, nil); status != 200 {
		t.Fatalf("customer video: %d", status)
	}
	got := stub.deliveries()
	if len(got) != 1 || got[0].headers.Get("X-Hub-Signature-256") != SignFacebook(testSecret, got[0].body) {
		t.Fatalf("delivery: %+v", got)
	}
	var batch struct {
		Entry []struct {
			Messaging []struct {
				Message struct {
					Text        string `json:"text"`
					Attachments []struct {
						Type    string `json:"type"`
						Payload struct {
							URL string `json:"url"`
						} `json:"payload"`
					} `json:"attachments"`
				} `json:"message"`
			} `json:"messaging"`
		} `json:"entry"`
	}
	if json.Unmarshal(got[0].body, &batch) != nil {
		t.Fatal(string(got[0].body))
	}
	att := batch.Entry[0].Messaging[0].Message.Attachments
	if len(att) != 1 || att[0].Type != "video" || !strings.HasPrefix(att[0].Payload.URL, "https://mockplatform:8443/media/clip.mp4?m=") {
		t.Fatalf("attachment: %s", got[0].body)
	}
	status, body, ct := get(t, mock.URL+"/media/clip.mp4", "")
	if status != 200 || ct != "video/mp4" || !bytes.Equal(body, fixtureBytes(fixtureVideo)) {
		t.Fatalf("media download: %d %s", status, ct)
	}

	var profile struct {
		Name       string `json:"name"`
		ProfilePic string `json:"profile_pic"`
	}
	if status := call(t, "GET", mock.URL+"/v21.0/77001234?fields=first_name,last_name,name,profile_pic", token, nil, &profile); status != 200 || profile.Name != "Khách Facebook 1234" || !strings.HasPrefix(profile.ProfilePic, "https://mockplatform:8443/media/avatar.jpg") {
		t.Fatalf("profile: %d %+v", status, profile)
	}
	if status := call(t, "GET", mock.URL+"/v21.0/77001234", "wrong-token", nil, nil); status != 400 {
		t.Fatalf("profile auth: %d", status)
	}

	send := func(url string) (int, map[string]any) {
		var out map[string]any
		status := call(t, "POST", mock.URL+"/v21.0/"+pageID+"/messages", token, map[string]any{"recipient": map[string]string{"id": "77001234"}, "message": map[string]any{"attachment": map[string]any{"type": "image", "payload": map[string]any{"url": url, "is_reusable": false}}}}, &out)
		return status, out
	}
	if status, out := send(storage.URL + "/bucket/object"); status != 200 || out["message_id"] == nil {
		t.Fatalf("attachment send: %d %+v", status, out)
	}
	status, out := send(storage.URL + "/missing")
	errBody, _ := out["error"].(map[string]any)
	if status != 400 || errBody["code"] != float64(100) || errBody["error_subcode"] != float64(2018047) {
		t.Fatalf("unreachable attachment: %d %+v", status, out)
	}
	var list struct {
		Messages []Message `json:"messages"`
	}
	call(t, "GET", mock.URL+"/mock/messages?platform=facebook", "", nil, &list)
	var sent []Message
	for _, m := range list.Messages {
		if m.Direction == "outbound" {
			sent = append(sent, m)
		}
	}
	if len(sent) != 2 || sent[0].Attachment == nil || !sent[0].Attachment.Fetched || sent[1].Status != 400 {
		t.Fatalf("captured: %+v", sent)
	}
}

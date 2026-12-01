package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

const fixtureToken = "123456:AAFixtureSecretPart_abcdefghijklmnopq"

func TestTokenShape(t *testing.T) {
	if !ValidToken(fixtureToken) || TokenBotID(fixtureToken) != "123456" {
		t.Fatal("valid token")
	}
	for _, bad := range []string{"", "123456", "abc:AAFixtureSecretPart_abcdefghijklmnopq", "123456:short", "123456:AAFixture Secret_abcdefghijklmnopqrstu"} {
		if ValidToken(bad) {
			t.Fatal("accepted malformed token", bad)
		}
	}
}

func TestBotAPICallsAndClassification(t *testing.T) {
	var lastBody map[string]any
	status, reply := 200, `{"ok":true,"result":true}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/bot"+fixtureToken+"/") {
			w.WriteHeader(404)
			io.WriteString(w, `{"ok":false,"error_code":404,"description":"Not Found"}`)
			return
		}
		data, _ := io.ReadAll(r.Body)
		lastBody = map[string]any{}
		_ = json.Unmarshal(data, &lastBody)
		switch strings.TrimPrefix(r.URL.Path, "/bot"+fixtureToken+"/") {
		case "getMe":
			io.WriteString(w, `{"ok":true,"result":{"id":123456,"is_bot":true,"first_name":"Shop Bot","username":"shop_bot"}}`)
		default:
			w.WriteHeader(status)
			io.WriteString(w, reply)
		}
	}))
	defer server.Close()
	api := NewBotAPI(server.URL)
	ctx := context.Background()
	bot, err := api.GetMe(ctx, fixtureToken)
	if err != nil || bot.ID != "123456" || bot.DisplayName != "Shop Bot" || bot.Username != "shop_bot" {
		t.Fatal("getMe", err, bot)
	}
	if _, err := api.GetMe(ctx, "999:AAFixtureSecretPart_abcdefghijklmnopq"); !errors.Is(err, ErrInvalidToken) {
		t.Fatal("rejected token must be invalid", err)
	}
	if err := api.SetWebhook(ctx, fixtureToken, "https://hooks.example/webhooks/telegram/id", "secret"); err != nil || lastBody["secret_token"] != "secret" || lastBody["url"] != "https://hooks.example/webhooks/telegram/id" {
		t.Fatal("setWebhook", err, lastBody)
	}
	if updates, _ := lastBody["allowed_updates"].([]any); len(updates) != 1 || updates[0] != "message" {
		t.Fatal("allowed_updates", lastBody)
	}
	if err := api.DeleteWebhook(ctx, fixtureToken); err != nil || lastBody["drop_pending_updates"] != true {
		t.Fatal("deleteWebhook", err, lastBody)
	}
	reply = `{"ok":true,"result":{"message_id":77}}`
	id, err := api.SendText(ctx, "123456", fixtureToken, "42", "hello")
	if err != nil || id != "77" || lastBody["chat_id"] != "42" || lastBody["text"] != "hello" {
		t.Fatal("sendMessage", err, id, lastBody)
	}
	for _, c := range []struct {
		status   int
		desc     string
		category string
		unknown  bool
	}{
		{403, "Forbidden: bot was blocked by the user", delivery.ErrorBotBlocked, false},
		{403, "Forbidden: user is deactivated", delivery.ErrorBotBlocked, false},
		{400, "Bad Request: chat not found", delivery.ErrorChatNotFound, false},
		{401, "Unauthorized", delivery.ErrorAuthExpired, false},
		{429, "Too Many Requests: retry after 5", delivery.ErrorRateLimit, false},
		{400, "Bad Request: message is too long", delivery.ErrorTransport, false},
		{502, "Bad Gateway", delivery.ErrorTransport, true},
	} {
		status, reply = c.status, `{"ok":false,"error_code":0,"description":"`+c.desc+`"}`
		_, err := api.SendText(ctx, "123456", fixtureToken, "42", "hello")
		var pe *plugin.ProviderError
		if !errors.As(err, &pe) || pe.Category != c.category || pe.Unknown != c.unknown || strings.Contains(err.Error(), fixtureToken) {
			t.Fatal("classification", c, err)
		}
	}
	if _, err := api.SendText(ctx, "123456", "bad", "42", "hello"); !isCategory(err, delivery.ErrorAuthExpired) {
		t.Fatal("malformed stored token must surface as auth_expired", err)
	}
}

func isCategory(err error, category string) bool {
	var pe *plugin.ProviderError
	return errors.As(err, &pe) && pe.Category == category
}

func TestTimeoutIsUnknownAndHidesToken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
	}))
	defer server.Close()
	api := NewBotAPI(server.URL)
	api.Client.Timeout = 20 * time.Millisecond
	_, err := api.SendText(context.Background(), "123456", fixtureToken, "42", "hello")
	var pe *plugin.ProviderError
	if !errors.As(err, &pe) || !pe.Unknown || pe.Category != delivery.ErrorTransport || strings.Contains(err.Error(), fixtureToken) {
		t.Fatal("timeout must be unknown and sanitized", err)
	}
}

func TestBotAPIFilesAndProfilePhotos(t *testing.T) {
	var method string
	var body map[string]any
	status, reply := 200, ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/bot"+fixtureToken+"/") {
			w.WriteHeader(404)
			return
		}
		method = strings.TrimPrefix(r.URL.Path, "/bot"+fixtureToken+"/")
		data, _ := io.ReadAll(r.Body)
		body = map[string]any{}
		_ = json.Unmarshal(data, &body)
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	defer server.Close()
	api := NewBotAPI(server.URL)
	ctx := context.Background()

	reply = `{"ok":true,"result":{"file_id":"f1","file_unique_id":"u","file_size":1234,"file_path":"photos/file_7.jpg"}}`
	file, err := api.GetFile(ctx, fixtureToken, "f1")
	if err != nil || file.Path != "photos/file_7.jpg" || file.Size != 1234 || method != "getFile" || body["file_id"] != "f1" {
		t.Fatal("getFile", err, file, method, body)
	}
	if got := api.FileURL(fixtureToken, file.Path); got != server.URL+"/file/bot"+fixtureToken+"/photos/file_7.jpg" {
		t.Fatal("file url", got)
	}
	for _, bad := range []string{`"../secret"`, `"/etc/passwd"`, `""`, `"a b"`, `"x?y=1"`} {
		reply = `{"ok":true,"result":{"file_id":"f1","file_path":` + bad + `}}`
		if _, err := api.GetFile(ctx, fixtureToken, "f1"); err == nil {
			t.Fatal("unsafe file path accepted", bad)
		}
	}
	status, reply = 400, `{"ok":false,"description":"Bad Request: file is too big"}`
	_, err = api.GetFile(ctx, fixtureToken, "f1")
	var pe *plugin.ProviderError
	if !errors.As(err, &pe) || pe.Code != "400" || strings.Contains(err.Error(), fixtureToken) || strings.Contains(err.Error(), "f1") {
		t.Fatal("getFile error must be sanitized", err)
	}
	if _, err := api.GetFile(ctx, "bad-token", "f1"); !errors.Is(err, ErrInvalidToken) {
		t.Fatal("malformed token", err)
	}

	status, reply = 200, `{"ok":true,"result":{"total_count":2,"photos":[[{"file_id":"a","width":160,"height":160,"file_size":10},{"file_id":"b","width":640,"height":640}]]}}`
	sizes, err := api.GetUserProfilePhotos(ctx, fixtureToken, "42")
	if err != nil || method != "getUserProfilePhotos" || body["user_id"] != float64(42) || body["limit"] != float64(1) {
		t.Fatal("getUserProfilePhotos request", err, method, body)
	}
	if len(sizes) != 2 || sizes[0] != (plugin.PhotoSize{FileID: "a", Width: 160, Height: 160, FileSize: 10}) || sizes[1].FileID != "b" {
		t.Fatal("photo sizes", sizes)
	}
	reply = `{"ok":true,"result":{"total_count":0,"photos":[]}}`
	if sizes, err = api.GetUserProfilePhotos(ctx, fixtureToken, "42"); err != nil || sizes != nil {
		t.Fatal("no photo", sizes, err)
	}
	if _, err = api.GetUserProfilePhotos(ctx, fixtureToken, "not-a-user"); err == nil {
		t.Fatal("invalid user id accepted")
	}
	status, reply = 503, `{"ok":false,"description":"Service Unavailable"}`
	if _, err = api.GetUserProfilePhotos(ctx, fixtureToken, "42"); !errors.As(err, &pe) || !pe.Unknown || pe.Code != "503" {
		t.Fatal("server error", err)
	}
}

func TestBotAPISendMedia(t *testing.T) {
	const presigned = "https://r2.example/t/x/full.jpg?X-Amz-Signature=secret-signature"
	var method string
	var lastBody map[string]any
	status, reply := 200, `{"ok":true,"result":{"message_id":91}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = strings.TrimPrefix(r.URL.Path, "/bot"+fixtureToken+"/")
		data, _ := io.ReadAll(r.Body)
		lastBody = map[string]any{}
		_ = json.Unmarshal(data, &lastBody)
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	defer server.Close()
	api := NewBotAPI(server.URL)
	ctx := context.Background()
	for _, c := range []struct{ kind, method, param string }{{"image", "sendPhoto", "photo"}, {"video", "sendVideo", "video"}, {"file", "sendDocument", "document"}} {
		id, err := api.SendMedia(ctx, "123456", fixtureToken, "42", plugin.OutboundMedia{Kind: c.kind, URL: presigned, Filename: "a.jpg"})
		if err != nil || id != "91" || method != c.method || len(lastBody) != 2 || lastBody["chat_id"] != "42" || lastBody[c.param] != presigned {
			t.Fatal("send media", c, id, err, method, lastBody)
		}
	}
	for _, c := range []struct {
		status   int
		desc     string
		category string
		unknown  bool
	}{
		{400, "Bad Request: wrong file identifier/HTTP URL specified", plugin.ErrorMediaRejected, false},
		{400, "Bad Request: failed to get HTTP URL content", plugin.ErrorMediaRejected, false},
		{400, "Bad Request: wrong type of the web page content", plugin.ErrorMediaRejected, false},
		{400, "Bad Request: FILE IS TOO BIG", plugin.ErrorMediaRejected, false},
		{400, "Bad Request: chat not found", delivery.ErrorChatNotFound, false},
		{403, "Forbidden: bot was blocked by the user", delivery.ErrorBotBlocked, false},
		{429, "Too Many Requests: retry after 5", delivery.ErrorRateLimit, false},
		{500, "file is too big", delivery.ErrorTransport, true},
	} {
		status, reply = c.status, `{"ok":false,"error_code":0,"description":"`+c.desc+`"}`
		_, err := api.SendMedia(ctx, "123456", fixtureToken, "42", plugin.OutboundMedia{Kind: "image", URL: presigned})
		var pe *plugin.ProviderError
		if !errors.As(err, &pe) || pe.Category != c.category || pe.Unknown != c.unknown || strings.Contains(err.Error(), fixtureToken) || strings.Contains(err.Error(), "secret-signature") {
			t.Fatal("classification", c, err)
		}
	}
	// Text sends keep the plain classification even for a media-like description.
	status, reply = 400, `{"ok":false,"description":"Bad Request: file is too big"}`
	if _, err := api.SendText(ctx, "123456", fixtureToken, "42", "hi"); !isCategory(err, delivery.ErrorTransport) {
		t.Fatal("sendMessage classification changed", err)
	}
	method = ""
	if _, err := api.SendMedia(ctx, "123456", fixtureToken, "42", plugin.OutboundMedia{Kind: "audio", URL: presigned}); !isCategory(err, plugin.ErrorMediaUnavailable) || method != "" {
		t.Fatal("an unsupported kind fails definitively without a request", err)
	}
	if _, err := api.SendMedia(ctx, "123456", "bad", "42", plugin.OutboundMedia{Kind: "image", URL: presigned}); !isCategory(err, delivery.ErrorAuthExpired) {
		t.Fatal("malformed stored token must surface as auth_expired", err)
	}
	api.BaseURL = "http://127.0.0.1:1"
	_, err := api.SendMedia(ctx, "123456", fixtureToken, "42", plugin.OutboundMedia{Kind: "video", URL: presigned})
	var pe *plugin.ProviderError
	if !errors.As(err, &pe) || !pe.Unknown || strings.Contains(err.Error(), "secret-signature") || strings.Contains(err.Error(), fixtureToken) {
		t.Fatal("network failure must be unknown and sanitized", err)
	}
}

package mockplatform

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The mock must serve every publishing path the connector's Facebook plugin uses; the plugin lives in another module,
// so this checks the routes and answers directly.
func TestPublishingRoutes(t *testing.T) {
	s := New(Config{AppID: "mock-app", AppSecret: testSecret, Pages: 1})
	server := httptest.NewServer(s.Handler())
	defer server.Close()
	page := s.pages[0]
	post := func(path, body, auth string) (int, string) {
		req, err := http.NewRequest(http.MethodPost, server.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Authorization", auth)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(data)
	}
	bearer := "Bearer " + page.token
	for _, edge := range []struct{ path, form, want string }{
		{"/v21.0/" + page.ID + "/feed", "message=hi", `"id"`},
		{"/v21.0/" + page.ID + "/photos", "url=https%3A%2F%2Fx", `"post_id"`},
		{"/v21.0/" + page.ID + "/videos", "file_url=https%3A%2F%2Fx", `"id"`},
		{"/v21.0/" + page.ID + "/video_reels", "upload_phase=start", `"video_id"`},
	} {
		if code, body := post(edge.path, edge.form, bearer); code != 200 || !strings.Contains(body, edge.want) {
			t.Fatal(edge.path, code, body)
		}
	}
	if code, body := post("/v21.0/"+page.ID+"/feed", "message=mock:deny", bearer); code != 403 || !strings.Contains(body, `"code":200`) {
		t.Fatal("deny", code, body)
	}
	if code, _ := post("/v21.0/"+page.ID+"/feed", "message=hi", "Bearer wrong"); code != 400 {
		t.Fatal("token", code)
	}
}

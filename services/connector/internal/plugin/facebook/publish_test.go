package facebook

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin/plugintest"
)

func TestFacebookMeetsThePluginContract(t *testing.T) { plugintest.Run(t, FacebookPlugin{}) }

func TestCommitPostsToThePageFeed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path != "/v21.0/page-1/feed" || r.Header.Get("Authorization") != "Bearer token" || string(body) != "link=https%3A%2F%2Fexample.com&message=hi" {
			t.Error("unexpected request", r.URL.Path, string(body))
		}
		_, _ = w.Write([]byte(`{"id":"page-1_9"}`))
	}))
	defer server.Close()
	g := NewGraph(server.URL, "", "app", nil)
	got, err := g.Commit(context.Background(), plugin.PublishCredential{AccountID: "page-1", Token: "token"},
		plugin.PublishDraft{Format: publishing.FormatLink, Text: "hi", LinkURL: "https://example.com"}, nil)
	if err != nil || got.ExternalID != "page-1_9" || got.Pending {
		t.Fatal(got, err)
	}
}

func TestCommitFailuresSayWhetherThePostMayExist(t *testing.T) {
	for _, c := range []struct {
		status   int
		body     string
		category string
		unknown  bool
	}{
		{400, `{"error":{"code":190}}`, publishing.ErrorAuthExpired, false},
		{403, `{"error":{"code":200}}`, publishing.ErrorPermissionMissing, false},
		{400, `{"error":{"code":10}}`, publishing.ErrorPermissionMissing, false},
		{400, `{"error":{"code":32}}`, publishing.ErrorRateLimit, false},
		{400, `{"error":{"code":506}}`, publishing.ErrorInvalidContent, false},
		{400, `{"error":{"code":2}}`, publishing.ErrorTransport, true},
		{502, ``, publishing.ErrorTransport, true},
		{200, `not json`, publishing.ErrorTransport, true},
		{200, `{}`, publishing.ErrorTransport, true},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			_, _ = w.Write([]byte(c.body))
		}))
		_, err := NewGraph(server.URL, "", "app", nil).Commit(context.Background(), plugin.PublishCredential{AccountID: "p"}, plugin.PublishDraft{Text: "x"}, nil)
		server.Close()
		var pe *plugin.ProviderError
		if !errors.As(err, &pe) || pe.Category != c.category || pe.Unknown != c.unknown {
			t.Error(c.status, c.body, pe)
		}
	}
}

func TestAlbumUploadsUnpublishedThenPostsOnce(t *testing.T) {
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		calls = append(calls, r.URL.Path+" "+r.PostForm.Get("published"))
		if r.URL.Path == "/v21.0/p/photos" {
			_, _ = w.Write([]byte(`{"id":"ph-` + r.PostForm.Get("url")[len("https://cdn/"):] + `"}`))
			return
		}
		if r.PostForm.Get("attached_media[0]") != `{"media_fbid":"ph-a"}` || r.PostForm.Get("attached_media[1]") != `{"media_fbid":"ph-b"}` {
			t.Error("attached media", r.PostForm)
		}
		_, _ = w.Write([]byte(`{"id":"p_1"}`))
	}))
	defer server.Close()
	g := NewGraph(server.URL, "", "app", nil)
	credential := plugin.PublishCredential{AccountID: "p", Token: "t"}
	draft := plugin.PublishDraft{Format: publishing.FormatAlbum, Text: "hi", Media: []plugin.OutboundMedia{{Kind: "image", URL: "https://cdn/a"}, {Kind: "image", URL: "https://cdn/b"}}}
	if issues := (FacebookPlugin{}).Validate(draft); len(issues) != 0 {
		t.Fatal(issues)
	}
	state, wait, err := g.Prepare(context.Background(), credential, draft, nil)
	if err != nil || wait != 0 {
		t.Fatal(wait, err)
	}
	for _, value := range state {
		if strings.Contains(value, "http") {
			t.Fatal("state must not keep URLs", state)
		}
	}
	// Repeating Prepare uploads nothing again.
	if _, _, err = g.Prepare(context.Background(), credential, draft, state); err != nil {
		t.Fatal(err)
	}
	got, err := g.Commit(context.Background(), credential, draft, state)
	if err != nil || got.ExternalID != "p_1" || !slices.Equal(calls, []string{"/v21.0/p/photos false", "/v21.0/p/photos false", "/v21.0/p/feed "}) {
		t.Fatal(got, err, calls)
	}
}

func TestSinglePhotoPostsToPhotos(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.URL.Path != "/v21.0/p/photos" || r.PostForm.Get("url") != "https://cdn/a" || r.PostForm.Get("message") != "hi" {
			t.Error(r.URL.Path, r.PostForm)
		}
		_, _ = w.Write([]byte(`{"id":"ph-1","post_id":"p_9"}`))
	}))
	defer server.Close()
	got, err := NewGraph(server.URL, "", "app", nil).Commit(context.Background(), plugin.PublishCredential{AccountID: "p"},
		plugin.PublishDraft{Format: publishing.FormatPhoto, Text: "hi", Media: []plugin.OutboundMedia{{Kind: "image", URL: "https://cdn/a"}}}, nil)
	if err != nil || got.ExternalID != "p_9" {
		t.Fatal(got, err)
	}
}

func TestVideoAndReelCommitOnceThenPoll(t *testing.T) {
	status := `{"status":{"video_status":"processing"}}`
	var calls []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		calls = append(calls, r.Method+" "+r.URL.Path+" "+r.PostForm.Get("upload_phase"))
		switch {
		case r.Method == http.MethodGet:
			_, _ = w.Write([]byte(status))
		case r.URL.Path == "/video-upload/v21.0/77":
			if r.Header.Get("file_url") != "https://cdn/v" || r.Header.Get("Authorization") != "OAuth t" {
				t.Error("upload headers")
			}
			_, _ = w.Write([]byte(`{"success":true}`))
		case r.URL.Path == "/v21.0/p/videos":
			if r.PostForm.Get("file_url") != "https://cdn/v" || r.PostForm.Get("description") != "hi" {
				t.Error("video form", r.PostForm)
			}
			_, _ = w.Write([]byte(`{"id":"55"}`))
		case r.PostForm.Get("upload_phase") == "start":
			// The response's upload URL must not be followed.
			_, _ = w.Write([]byte(`{"video_id":"77","upload_url":"https://evil.example/steal"}`))
		default:
			if r.PostForm.Get("video_id") != "77" || r.PostForm.Get("video_state") != "PUBLISHED" {
				t.Error("finish form", r.PostForm)
			}
			_, _ = w.Write([]byte(`{"success":true}`))
		}
	}))
	defer server.Close()
	g := NewGraph(server.URL, "", "app", nil)
	ctx := context.Background()
	c := plugin.PublishCredential{AccountID: "p", Token: "t"}
	draft := func(format string) plugin.PublishDraft {
		return plugin.PublishDraft{Format: format, Text: "hi", Media: []plugin.OutboundMedia{{Kind: "video", URL: "https://cdn/v"}}}
	}
	video, err := g.Commit(ctx, c, draft(publishing.FormatVideo), nil)
	if err != nil || !video.Pending || video.ExternalID != "55" {
		t.Fatal(video, err)
	}
	state, _, err := g.Prepare(ctx, c, draft(publishing.FormatReel), nil)
	if err != nil || state["video_id"] != "77" {
		t.Fatal(state, err)
	}
	reel, err := g.Commit(ctx, c, draft(publishing.FormatReel), state)
	if err != nil || !reel.Pending || reel.ExternalID != "77" {
		t.Fatal(reel, err)
	}
	if !slices.Equal(calls, []string{"POST /v21.0/p/videos ", "POST /v21.0/p/video_reels start", "POST /video-upload/v21.0/77 ", "POST /v21.0/p/video_reels finish"}) {
		t.Fatal(calls)
	}
	for _, step := range []struct {
		body              string
		committed         plugin.PublishResult
		pending, rejected bool
	}{
		{`{"status":{"video_status":"processing"}}`, video, true, false},
		{`{"status":{"video_status":"ready"}}`, video, false, false},
		// A ready file is not yet a published Reel.
		{`{"status":{"video_status":"ready","publishing_phase":{"status":"in_progress"}}}`, reel, true, false},
		{`{"status":{"video_status":"ready","publishing_phase":{"status":"completed","publish_status":"published"}}}`, reel, false, false},
		{`{"status":{"video_status":"processing","processing_phase":{"status":"error"}}}`, reel, false, true},
		{`{"status":{"video_status":"error"}}`, video, false, true},
	} {
		status = step.body
		got, err := g.Poll(ctx, c, step.committed)
		var pe *plugin.ProviderError
		rejected := errors.As(err, &pe) && pe.Category == publishing.ErrorInvalidContent && !pe.Unknown
		if rejected != step.rejected || (err == nil && got.Pending != step.pending) {
			t.Error(step.body, got.Pending, err)
		}
	}
}

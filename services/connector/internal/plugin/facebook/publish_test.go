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

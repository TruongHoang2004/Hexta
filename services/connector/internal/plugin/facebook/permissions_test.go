package facebook

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestPermissionsLeaveOutOtherPages(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/debug_token") || r.URL.Query().Get("access_token") != "app|secret" || r.URL.Query().Get("input_token") != "page-token" {
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`{"data":{"is_valid":true,"scopes":["pages_messaging","pages_manage_posts","pages_read_engagement"],
			"granular_scopes":[{"scope":"pages_messaging"},{"scope":"pages_manage_posts","target_ids":["other"]},{"scope":"pages_read_engagement","target_ids":["page","other"]}]}}`))
	}))
	defer server.Close()
	got, err := NewGraph(server.URL, "v21.0", "app", []byte("secret")).Permissions(context.Background(), "page", "page-token")
	if err != nil || !slices.Equal(got, []string{"pages_messaging", "pages_read_engagement"}) {
		t.Fatal(got, err)
	}
}

func TestAccountsFollowCursorsNotURLs(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("after") == "" {
			w.Write([]byte(`{"data":[{"id":"1","name":"A","access_token":"t1"}],"paging":{"cursors":{"after":"c1"},"next":"https://elsewhere.invalid/x"}}`))
			return
		}
		w.Write([]byte(`{"data":[{"id":"2","name":"B","access_token":"t2"}],"paging":{"cursors":{"after":"c2"}}}`))
	}))
	defer server.Close()
	pages, err := NewGraph(server.URL, "v21.0", "app", []byte("secret")).accounts(context.Background(), "user")
	if err != nil || len(pages) != 2 || calls != 2 {
		t.Fatal(pages, calls, err)
	}
}

package workspace

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const token = "workspace-directory-token-0123456789"

// fakeCore answers the internal workspace API contract of core-platform (services/api WorkspaceDirectoryController).
func fakeCore(t *testing.T) (*httptest.Server, *atomic.Int64) {
	t.Helper()
	calls := &atomic.Int64{}
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, body any) { _ = json.NewEncoder(w).Encode(body) }
	mux.HandleFunc("/api/v1/internal/v1/tenants/t1/scope", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		reply(w, map[string]bool{"active": true, "member": r.URL.Query().Get("actor") != "stranger", "admin": r.URL.Query().Get("actor") == "owner"})
	})
	mux.HandleFunc("/api/v1/internal/v1/tenants/t1/members", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		reply(w, map[string][]string{"members": {"owner"}})
	})
	mux.HandleFunc("/api/v1/internal/v1/tenants/t1/status", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		reply(w, map[string]bool{"active": true})
	})
	guarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
	server := httptest.NewServer(guarded)
	t.Cleanup(server.Close)
	return server, calls
}

func TestClientFollowsTheCoreContractAndCaches(t *testing.T) {
	server, calls := fakeCore(t)
	client, err := NewClient(server.URL, token)
	require.NoError(t, err)
	ctx := context.Background()

	active, member, admin, failure := client.Scope(ctx, "t1", "owner")
	require.Nil(t, failure)
	require.True(t, active && member && admin)
	_, member, admin, _ = client.Scope(ctx, "t1", "stranger")
	require.False(t, member || admin)
	current, failure := client.CurrentMembers(ctx, "t1", []string{"stranger", "owner"})
	require.Nil(t, failure)
	require.Equal(t, []string{"owner"}, current)
	on, failure := client.TenantActive(ctx, "t1")
	require.Nil(t, failure)
	require.True(t, on)

	before := calls.Load()
	client.Scope(ctx, "t1", "owner")
	client.TenantActive(ctx, "t1")
	require.Equal(t, before, calls.Load(), "repeated questions are answered from the cache")
}

func TestClientRefusesWeakConfigurationAndAWrongToken(t *testing.T) {
	server, _ := fakeCore(t)
	_, err := NewClient(server.URL, "short")
	require.Error(t, err)
	_, err = NewClient("ftp://core", token)
	require.Error(t, err)
	bad, err := NewClient(server.URL, "another-token-that-is-long-enough-0")
	require.NoError(t, err)
	_, _, _, failure := bad.Scope(context.Background(), "t1", "owner")
	require.NotNil(t, failure, "a refused request fails closed")
}

// With core down, standing and membership fail closed; the workspace status seen recently keeps answering so dispatch
// continues, and one never seen cannot be invented.
func TestClientOutagePolicy(t *testing.T) {
	server, _ := fakeCore(t)
	client, err := NewClient(server.URL, token)
	require.NoError(t, err)
	ctx := context.Background()
	on, failure := client.TenantActive(ctx, "t1")
	require.Nil(t, failure)
	require.True(t, on)
	client.Scope(ctx, "t1", "owner")

	server.Close()
	// Past the fresh window but within the stale limit.
	client.now = func() time.Time { return time.Now().Add(DefaultTTL + time.Second) }
	stale, failure := client.TenantActive(ctx, "t1")
	require.Nil(t, failure, "the workspace status falls back to a recent answer")
	require.True(t, stale)
	_, _, _, failure = client.Scope(ctx, "t1", "owner")
	require.NotNil(t, failure, "standing fails closed once the cache expired")
	_, failure = client.CurrentMembers(ctx, "t1", []string{"x"})
	require.NotNil(t, failure)
	_, failure = client.TenantActive(ctx, "unseen")
	require.NotNil(t, failure)

	client.now = func() time.Time { return time.Now().Add(DefaultStale + time.Minute) }
	_, failure = client.TenantActive(ctx, "t1")
	require.NotNil(t, failure, "a status older than the stale limit is no longer served")
}

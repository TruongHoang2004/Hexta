package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/stretchr/testify/require"
)

func TestPreviewClientTransportAndMapping(t *testing.T) {
	var seen previewRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/internal/v1/preview", r.URL.Path)
		require.Equal(t, "Bearer fixture-token", r.Header.Get("Authorization"))
		require.NoError(t, json.NewDecoder(r.Body).Decode(&seen))
		_, _ = w.Write([]byte(`{"simulated":true,"route":"generate","text":"Dạ còn ạ","script_id":null,"reason":"knowledge_answer_review",
			"confidence":0.9,"cited_source_ids":["product:p1"],"requires_review":true,"router":"jev","route_probability":0.8,"customer_intent":"purchase"}`))
	}))
	defer server.Close()
	cfg := &config.Config{}
	// A consult URL (with or without its path) selects the same host.
	cfg.AI.ConsultURL, cfg.AI.InternalToken = server.URL+"/internal/v1/consult", "fixture-token"
	client, err := NewPreviewClient(cfg)
	require.NoError(t, err)
	run, err := client.Preview(context.Background(), types.AIRunRequest{TenantID: "tenant", Message: "còn không", AllowKnowledgeAnswer: true,
		Scripts: []types.AIScript{{ID: "v1", Trigger: "ship", Text: "30k"}}, History: []types.AIHistoryItem{{Role: "user", Text: "hi"}}, Constraints: []string{"Xưng em"},
		KnowledgeTags: []string{"giày"}})
	require.NoError(t, err)
	require.Equal(t, "tenant", seen.TenantID)
	require.Equal(t, []string{"giày"}, seen.KnowledgeTags)
	require.True(t, seen.Scripts[0].Active)
	require.Equal(t, []previewMessage{{Role: "user", Text: "hi"}}, seen.History)
	require.Equal(t, types.AIRunSucceeded, run.Status)
	require.Equal(t, "generate", run.Route)
	require.Equal(t, "Dạ còn ạ", run.Text)
	require.Equal(t, []string{"product:p1"}, run.CitedSourceIDs)
	require.True(t, run.RequiresReview && run.Simulated)
	require.Equal(t, types.CustomerIntentPurchase, run.CustomerIntent)
}

func TestPreviewClientFailuresAreSafe(t *testing.T) {
	unconfigured, err := NewPreviewClient(&config.Config{})
	require.NoError(t, err)
	_, err = unconfigured.Preview(context.Background(), types.AIRunRequest{})
	require.True(t, errors.Is(err, types.ErrAIUnavailable))

	for name, handler := range map[string]http.HandlerFunc{
		"service error": func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "boom secret detail", http.StatusServiceUnavailable)
		},
		"bad json": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("nope")) },
	} {
		server := httptest.NewServer(handler)
		cfg := &config.Config{}
		cfg.AI.ConsultURL, cfg.AI.InternalToken = server.URL, "fixture-token"
		client, err := NewPreviewClient(cfg)
		require.NoError(t, err)
		_, err = client.Preview(context.Background(), types.AIRunRequest{Message: "x"})
		require.Error(t, err, name)
		require.NotContains(t, err.Error(), "secret", name)
		server.Close()
	}
	bad := &config.Config{}
	bad.AI.ConsultURL = "http://x"
	_, err = NewPreviewClient(bad)
	require.Error(t, err, "a URL without a token is rejected")
}

// A playbook with no style lines sends no constraints: the body must carry an empty list, never null (the AI service
// answers null with 422 and the playground showed "AI unreachable").
func TestPreviewClientSendsEmptyListsNotNull(t *testing.T) {
	var raw map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, json.NewDecoder(r.Body).Decode(&raw))
		_, _ = w.Write([]byte(`{"route":"human","reason":"x"}`))
	}))
	defer server.Close()
	cfg := &config.Config{}
	cfg.AI.ConsultURL, cfg.AI.InternalToken = server.URL, "fixture-token"
	client, err := NewPreviewClient(cfg)
	require.NoError(t, err)
	_, err = client.Preview(context.Background(), types.AIRunRequest{TenantID: "tenant", Message: "hi"})
	require.NoError(t, err)
	for _, key := range []string{"constraints", "scripts", "history", "knowledge_tags"} {
		require.NotNil(t, raw[key], key)
	}
}

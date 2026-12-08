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

func TestCaptionClient(t *testing.T) {
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/internal/v1/caption", r.URL.Path)
		require.Equal(t, "Bearer fixture-token", r.Header.Get("Authorization"))
		var body map[string]string
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, "sale", body["brief"])
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"text":" Sale! ","simulated":true,"detail":"secret"}`))
	}))
	defer server.Close()
	cfg := &config.Config{}
	cfg.AI.ConsultURL, cfg.AI.InternalToken = server.URL+"/internal/v1/consult", "fixture-token"
	client, err := NewCaptionClient(cfg)
	require.NoError(t, err)
	got, err := client.Caption(context.Background(), types.CaptionRequest{Brief: "sale", Language: "vi"})
	require.NoError(t, err)
	require.Equal(t, types.Caption{Text: "Sale!", Simulated: true}, got)
	status = http.StatusServiceUnavailable
	_, err = client.Caption(context.Background(), types.CaptionRequest{Brief: "sale"})
	require.True(t, errors.Is(err, types.ErrAIUnavailable))
	unconfigured, err := NewCaptionClient(&config.Config{})
	require.NoError(t, err)
	_, err = unconfigured.Caption(context.Background(), types.CaptionRequest{})
	require.True(t, errors.Is(err, types.ErrAIUnavailable))
}

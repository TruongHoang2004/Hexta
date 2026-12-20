package botaction

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/bottoken"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The send action carries the AI token use of the candidate so the API can keep it for tenant statistics (EPIC-012).
func TestSendCarriesTokenUsage(t *testing.T) {
	var body map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(raw, &body))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"proposal_id":"p1","status":"pending"}}`))
	}))
	t.Cleanup(server.Close)
	signer, err := bottoken.New("bot-action-client-test-secret-32-bytes")
	require.NoError(t, err)
	client, err := New(server.URL, signer)
	require.NoError(t, err)
	tenant, agent := uuid.NewString(), uuid.NewString()

	_, err = client.Send(context.Background(), tenant, agent, "turn", types.BotSendInput{
		RequestID: "r1", Route: types.RouteAnswer, Source: types.SourceAI, Text: "Dạ",
		Usage: types.TokenUsage{InputTokens: 1200, OutputTokens: 80, CachedInputTokens: 900}})
	require.NoError(t, err)
	require.EqualValues(t, 1200, body["input_tokens"])
	require.EqualValues(t, 80, body["output_tokens"])
	require.EqualValues(t, 900, body["cached_input_tokens"])

	// A script answer used no AI: the fields are left out and an older API ignores nothing it does not know.
	body = nil
	_, err = client.Send(context.Background(), tenant, agent, "turn", types.BotSendInput{RequestID: "r2", Route: types.RouteScript, Source: types.SourceScript, ScriptVersionID: "v1"})
	require.NoError(t, err)
	require.NotContains(t, body, "input_tokens")
}

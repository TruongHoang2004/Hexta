// Package e2e runs end-to-end scenarios (tenants, channels, media, bot replies) against a deployed environment by URL
// only: the API (HEXTA_API_URL), the web app (HEXTA_WEB_URL) and the provider mock (HEXTA_MOCK_URL) that the
// environment's connector talks to instead of Meta and Telegram. It never execs into containers or opens databases.
// It is skipped unless HEXTA_E2E=1, so `go test ./...` never needs an environment.
package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var (
	apiURL  = strings.TrimRight(os.Getenv("HEXTA_API_URL"), "/")
	webURL  = strings.TrimRight(os.Getenv("HEXTA_WEB_URL"), "/")
	mockURL = strings.TrimRight(os.Getenv("HEXTA_MOCK_URL"), "/")
)

func requireStack(t *testing.T) {
	t.Helper()
	if os.Getenv("HEXTA_E2E") != "1" {
		t.Skip("set HEXTA_E2E=1, HEXTA_API_URL, HEXTA_WEB_URL and HEXTA_MOCK_URL to run against an environment")
	}
	if apiURL == "" || webURL == "" || mockURL == "" {
		t.Fatal("HEXTA_API_URL, HEXTA_WEB_URL and HEXTA_MOCK_URL are required")
	}
}

// httpClient never follows redirects, so the OAuth tests can read each hop.
var httpClient = &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type api struct {
	t     *testing.T
	token string
	email string
}

// call sends a JSON request to the API and decodes the response's data field into out. It fails the test unless the
// status equals want; any 2xx satisfies a 2xx want.
func (a *api) call(method, path string, body, out any, want int) {
	a.t.Helper()
	status, raw := a.do(method, path, body)
	if status != want && !(want/100 == 2 && status/100 == 2) {
		a.t.Fatalf("%s %s: status %d, want %d: %s", method, path, status, want, raw)
	}
	if out != nil {
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(raw, &env); err != nil || json.Unmarshal(env.Data, out) != nil {
			a.t.Fatalf("%s %s: decode: %s", method, path, raw)
		}
	}
}

func (a *api) do(method, path string, body any) (int, []byte) {
	a.t.Helper()
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	target := path
	if !strings.HasPrefix(path, "http") {
		target = apiURL + "/api/v1" + path
	}
	req, _ := http.NewRequest(method, target, reader)
	req.Header.Set("Content-Type", "application/json")
	if method != http.MethodGet {
		req.Header.Set("Idempotency-Key", uuid.NewString())
	}
	if a.token != "" && strings.HasPrefix(target, apiURL) {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	res, err := httpClient.Do(req)
	if err != nil {
		a.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

// eventually retries check until it returns true or the deadline passes.
func eventually(t *testing.T, what string, timeout time.Duration, check func() bool, last ...func() string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	for _, l := range last {
		t.Logf("last state: %s", l())
	}
	t.Fatalf("timed out waiting for %s", what)
}

func uniq(prefix string) string {
	return fmt.Sprintf("%s%d", prefix, time.Now().UnixNano()%1_000_000_000)
}

// ownerAgentID returns the workspace owner's human agent. Every scenario uses a fresh tenant whose only member is
// the owner, so the first active human agent is the owner's.
func (f fixture) ownerAgentID(t *testing.T) string {
	t.Helper()
	var agents struct {
		Items []struct {
			ID     string `json:"id"`
			Type   string `json:"type"`
			Status string `json:"status"`
		} `json:"items"`
	}
	f.owner.call("GET", f.path("/agents"), nil, &agents, 200)
	for _, a := range agents.Items {
		if a.Type == "human" && a.Status == "active" {
			return a.ID
		}
	}
	t.Fatal("no active human agent for the workspace owner")
	return ""
}

// claim takes a turn as the workspace owner: the legacy claim route was replaced by transferring the turn to the
// caller's own human agent (agent conversation migration P9).
func (f fixture) claim(t *testing.T, turnID string, version int64) {
	t.Helper()
	f.owner.call("POST", f.path("/turns/"+turnID+"/actions/transfer"), map[string]any{"expected_turn_version": version, "to_agent_id": f.ownerAgentID(t)}, nil, 200)
}

// versionConflict reports whether an agent action answered 409 TURN_VERSION_CONFLICT: the turn changed between the
// caller's read and its write (a bot decision or a new customer message), so the action may be retried with a fresh
// read. Every other failure is final.
func versionConflict(status int, raw []byte) bool {
	var body struct {
		Code string `json:"code"`
	}
	return status == http.StatusConflict && json.Unmarshal(raw, &body) == nil && body.Code == "TURN_VERSION_CONFLICT"
}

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

// actionAttempts bounds the retries of a conversation action after a version conflict.
const actionAttempts = 20

// claim takes a conversation as the workspace owner with the thread action claim (EPIC-013 R4): it claims a waiting
// conversation or takes one over from the bot, at the thread version an authoritative read shows. A thread version
// conflict (the conversation changed state between the read and the claim) is retried with a fresh read; any other
// failure fails the test. It returns the conversation with the owner's new session.
func (f fixture) claim(t *testing.T, threadID string) conversation {
	t.Helper()
	return f.threadAction(t, threadID, "claim", nil)
}

// threadAction posts a thread action (claim, assign, return-to-bot) with the current expected_thread_version, retried
// after a thread version conflict, and returns the conversation it answers with.
func (f fixture) threadAction(t *testing.T, threadID, action string, body map[string]any) conversation {
	t.Helper()
	for attempt := 1; ; attempt++ {
		request := map[string]any{"expected_thread_version": f.detail(t, threadID).Conversation.Thread.Version}
		for key, value := range body {
			request[key] = value
		}
		status, raw := f.owner.do("POST", f.path("/conversations/"+threadID+"/actions/"+action), request)
		if status/100 == 2 {
			var env struct {
				Data conversation `json:"data"`
			}
			if err := json.Unmarshal(raw, &env); err != nil {
				t.Fatalf("%s %s: decode: %s", action, threadID, raw)
			}
			return env.Data
		}
		if !versionConflict(status, raw) || attempt == actionAttempts {
			t.Fatalf("%s %s: %d %s", action, threadID, status, raw)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// sendOn sends a reply as the workspace owner on the session the owner handles (session action send). Every attempt
// carries the same client_message_id, so a retry after a session version conflict (a customer message arrived
// meanwhile) cannot send twice; any other failure fails the test. It returns the first message stored.
func (f fixture) sendOn(t *testing.T, threadID, text string, attachments []string) message {
	t.Helper()
	client := uuid.NewString()
	for attempt := 1; ; attempt++ {
		turn := f.detail(t, threadID).Conversation.Turn
		if turn == nil || turn.Lifecycle != "open" || turn.HandlerKind != "member" {
			t.Fatalf("send on %s: the owner does not handle the conversation: %+v", threadID, turn)
		}
		body := map[string]any{"client_message_id": client, "text": text, "attachments": attachments, "expected_turn_version": turn.Version}
		status, raw := f.owner.do("POST", f.path("/turns/"+turn.ID+"/actions/send"), body)
		if status/100 == 2 {
			var env struct {
				Data message `json:"data"`
			}
			if err := json.Unmarshal(raw, &env); err != nil {
				t.Fatalf("send on %s: decode: %s", threadID, raw)
			}
			return env.Data
		}
		if !versionConflict(status, raw) || attempt == actionAttempts {
			t.Fatalf("send on %s: %d %s", threadID, status, raw)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// versionConflict reports whether an action answered 409 TURN_VERSION_CONFLICT or THREAD_VERSION_CONFLICT: the
// session or the conversation changed between the caller's read and its write (a bot decision, a new customer message
// or a state change), so the action may be retried with a fresh read. Every other failure is final.
func versionConflict(status int, raw []byte) bool {
	var body struct {
		Code string `json:"code"`
	}
	return status == http.StatusConflict && json.Unmarshal(raw, &body) == nil && (body.Code == "TURN_VERSION_CONFLICT" || body.Code == "THREAD_VERSION_CONFLICT")
}

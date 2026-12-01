// Package localstack runs end-to-end scenarios (media, bot replies) against the local stack started with
// ./scripts/local.sh --media up --build -d --wait (mock providers, media service and local S3). It is skipped unless
// HEXTA_LOCAL_E2E=1, so `go test ./...` never needs the stack.
package localstack

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

var (
	apiURL  = env("HEXTA_API_URL", "http://localhost:8080")
	mockURL = env("HEXTA_MOCK_URL", "http://localhost:58090")
	repo    = env("HEXTA_REPO", "../../..")
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func requireStack(t *testing.T) {
	t.Helper()
	if os.Getenv("HEXTA_LOCAL_E2E") != "1" {
		t.Skip("set HEXTA_LOCAL_E2E=1 with the local media stack running")
	}
}

// httpClient resolves *.localhost to loopback, as browsers do, so presigned URLs for s3.localhost work from the host.
var httpClient = &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{
	DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err == nil && strings.HasSuffix(host, ".localhost") {
			addr = net.JoinHostPort("127.0.0.1", port)
		}
		return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, network, addr)
	},
}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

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

// compose runs a command in the local stack, e.g. the platform-operator CLI.
func compose(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("./scripts/local.sh", append([]string{"--media"}, args...)...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("local.sh %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func uniq(prefix string) string {
	return fmt.Sprintf("%s%d", prefix, time.Now().UnixNano()%1_000_000_000)
}

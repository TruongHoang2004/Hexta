package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/gin-gonic/gin"
)

func commandRouteEngine(handle func(string) gin.HandlerFunc) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	registerMessagingCommandRoutes(engine.Group("/tenants/:tenantID"), handle)
	return engine
}

func TestMessagingCommandRoutesAreAllWrites(t *testing.T) {
	engine := commandRouteEngine((&MessagingCommandGateway{}).Handle)
	routes := engine.Routes()
	// 6 conversation commands (simulator, attachments, close, outcome), the 3 thread actions (EPIC-013 R4), the 2
	// session actions, ask-bot and the 2 draft actions. resolve was removed in R4 (no needs-human flag).
	if len(routes) != 14 {
		t.Fatalf("want 14 command routes, got %d", len(routes))
	}
	paths := map[string]bool{}
	for _, route := range routes {
		if route.Method != http.MethodPost {
			t.Fatalf("command side must only expose writes, found %s %s", route.Method, route.Path)
		}
		paths[route.Path] = true
	}
	for _, action := range []string{"claim", "assign", "return-to-bot"} {
		if !paths["/tenants/:tenantID/conversations/:id/actions/"+action] {
			t.Fatalf("missing thread action %s", action)
		}
	}
	for _, action := range []string{"send", "transfer", "ask-bot"} {
		if !paths["/tenants/:tenantID/turns/:id/actions/"+action] {
			t.Fatalf("missing session action %s", action)
		}
	}
	for _, removed := range []string{"/tenants/:tenantID/turns/:id/actions/resolve", "/tenants/:tenantID/turns/:id/actions/claim"} {
		if paths[removed] {
			t.Fatalf("removed route %s is still mounted", removed)
		}
	}
	for _, action := range []string{"approve", "reject"} {
		if !paths["/tenants/:tenantID/drafts/:draftID/"+action] {
			t.Fatalf("missing draft action %s", action)
		}
	}
}

// The gateway forwards the thread actions like every other write (the API process never writes conversations).
func TestMessagingCommandGatewayForwardsThreadActions(t *testing.T) {
	var gotPath string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	cfg := &config.Config{}
	cfg.Messaging.CommandURL = upstream.URL
	front := httptest.NewServer(commandRouteEngine(NewMessagingCommandGateway(cfg).Handle))
	defer front.Close()
	for _, action := range []string{"claim", "assign", "return-to-bot"} {
		resp, err := http.Post(front.URL+"/tenants/t1/conversations/c1/actions/"+action, "application/json", strings.NewReader(`{"expected_thread_version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK || gotPath != "/tenants/t1/conversations/c1/actions/"+action {
			t.Fatalf("%s not forwarded: status=%d path=%q", action, resp.StatusCode, gotPath)
		}
	}
}

func TestMessagingCommandGatewayWithoutTargetFailsClosed(t *testing.T) {
	engine := commandRouteEngine(NewMessagingCommandGateway(&config.Config{}).Handle)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/tenants/t1/turns/x/actions/transfer", strings.NewReader("{}")))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d", rec.Code)
	}
}

func TestMessagingCommandGatewayForwardsRequest(t *testing.T) {
	var gotPath, gotAuth, gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		gotPath, gotAuth, gotBody = r.URL.Path, r.Header.Get("Authorization"), string(body)
		w.WriteHeader(http.StatusCreated)
	}))
	defer upstream.Close()
	cfg := &config.Config{}
	cfg.Messaging.CommandURL = upstream.URL
	engine := commandRouteEngine(NewMessagingCommandGateway(cfg).Handle)
	front := httptest.NewServer(engine) // a real server: the proxy needs a CloseNotifier-capable writer
	defer front.Close()
	req, _ := http.NewRequest(http.MethodPost, front.URL+"/tenants/t1/turns/x/actions/transfer", strings.NewReader(`{"expected_version":1}`))
	req.Header.Set("Authorization", "Bearer token")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	rec := struct{ Code int }{resp.StatusCode}
	if rec.Code != http.StatusCreated || gotPath != "/tenants/t1/turns/x/actions/transfer" || gotAuth != "Bearer token" || gotBody != `{"expected_version":1}` {
		t.Fatalf("not forwarded intact: status=%d path=%q auth=%q body=%q", rec.Code, gotPath, gotAuth, gotBody)
	}
}

// TestMessagingCommandGatewaySendsCORSHeadersOnce reproduces the cross-origin Desk: this API's CORS middleware and
// the command process both set CORS headers, and browsers reject a doubled Access-Control-Allow-Origin.
func TestMessagingCommandGatewaySendsCORSHeadersOnce(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "http://localhost:3000")
		w.Header().Set("Access-Control-Allow-Credentials", "true")
		w.Header().Add("Vary", "Origin")
		w.Header().Add("Vary", "Accept-Encoding")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	cfg := &config.Config{}
	cfg.Messaging.CommandURL = upstream.URL
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(c *gin.Context) { // stands in for this API's CORS middleware
		c.Header("Access-Control-Allow-Origin", "http://localhost:3000")
		c.Header("Access-Control-Allow-Credentials", "true")
		c.Writer.Header().Add("Vary", "Origin")
	})
	registerMessagingCommandRoutes(engine.Group("/tenants/:tenantID"), NewMessagingCommandGateway(cfg).Handle)
	front := httptest.NewServer(engine)
	defer front.Close()
	resp, err := http.Post(front.URL+"/tenants/t1/turns/x/attachments", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if got := resp.Header.Values("Access-Control-Allow-Origin"); len(got) != 1 || got[0] != "http://localhost:3000" {
		t.Fatalf("Access-Control-Allow-Origin %q", got)
	}
	if got := resp.Header.Values("Access-Control-Allow-Credentials"); len(got) != 1 {
		t.Fatalf("Access-Control-Allow-Credentials %q", got)
	}
	vary := strings.Join(resp.Header.Values("Vary"), ",")
	if strings.Count(vary, "Origin") != 1 || !strings.Contains(vary, "Accept-Encoding") {
		t.Fatalf("Vary %q", vary)
	}
}

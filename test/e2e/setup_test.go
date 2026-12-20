package e2e

import (
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// testPassword is the throwaway accounts' password; every run registers fresh @example.test accounts.
const testPassword = "E2e-throwaway-pass1"

// fixture is one approved tenant with a connected Telegram bot and Facebook Page on the provider mock.
type fixture struct {
	owner    *api
	tenantID string
	botID    string
	pageID   string
}

func register(t *testing.T, prefix string) (*api, string) {
	a := &api{t: t, email: uniq(prefix) + "@example.test"}
	var out struct {
		AccessToken string `json:"access_token"`
		UserID      string `json:"user_id"`
	}
	a.call("POST", "/auth/register", map[string]string{"email": a.email, "password": testPassword}, &out, 200)
	a.token = out.AccessToken
	return a, out.UserID
}

// newTenant registers an owner, approves a tenant application with a separate platform operator account, and
// connects a mock Telegram bot and an unconnected mock Facebook Page.
func newTenant(t *testing.T) fixture {
	t.Helper()
	owner, _ := register(t, "owner")
	var app struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		TenantID string `json:"tenant_id"`
	}
	slug := uniq("shop-")
	owner.call("POST", "/tenant-requests", map[string]string{"name": "Shop " + slug, "slug": slug}, &app, 200)
	f := fixture{owner: owner, tenantID: app.TenantID}
	if app.Status != "approved" {
		// The environment does not auto-approve: review with an existing platform operator account.
		email, password := os.Getenv("HEXTA_E2E_OPERATOR_EMAIL"), os.Getenv("HEXTA_E2E_OPERATOR_PASSWORD")
		if email == "" || password == "" {
			t.Fatalf("tenant request %s is %s: set HEXTA_E2E_OPERATOR_EMAIL and HEXTA_E2E_OPERATOR_PASSWORD", app.ID, app.Status)
		}
		operator := &api{t: t, email: email}
		var login struct {
			AccessToken string `json:"access_token"`
		}
		operator.call("POST", "/auth/login", map[string]string{"email": email, "password": password}, &login, 200)
		operator.token = login.AccessToken
		var reviewed struct {
			TenantID string `json:"tenant_id"`
		}
		operator.call("POST", "/platform/tenant-requests/"+app.ID+"/review", map[string]string{"decision": "approved"}, &reviewed, 200)
		f.tenantID = reviewed.TenantID
	}
	if f.tenantID == "" {
		t.Fatalf("tenant %s not approved", slug)
	}

	// Telegram: the mock accepts any well-formed token and creates the bot.
	f.botID = uniqDigits(9)
	owner.call("POST", f.path("/channels/telegram/connections"), map[string]string{"bot_token": f.botID + ":" + strings.Repeat("A", 35)}, nil, 201)

	// Facebook: OAuth through the mock consent page, then connect the first Page.
	var start struct {
		AuthURL string `json:"auth_url"`
	}
	owner.call("POST", f.path("/channels/facebook/oauth/start"), map[string]string{"redirect_uri": webURL + "/channels/facebook/callback"}, &start, 200)
	_, page := owner.do("GET", onMock(t, start.AuthURL), nil)
	link := regexp.MustCompile(`class="ok" href="([^"]+)"`).FindSubmatch(page)
	if link == nil {
		t.Fatalf("mock consent page: %s", page)
	}
	back, err := url.Parse(strings.ReplaceAll(string(link[1]), "&amp;", "&"))
	if err != nil {
		t.Fatal(err)
	}
	var pages struct {
		OAuthSessionID string `json:"oauth_session_id"`
		Pages          []struct {
			PageID       string `json:"page_id"`
			Availability string `json:"availability"`
		} `json:"pages"`
	}
	owner.call("GET", "/channels/facebook/oauth/callback?code="+url.QueryEscape(back.Query().Get("code"))+"&state="+url.QueryEscape(back.Query().Get("state")), nil, &pages, 200)
	// Every scenario uses a fresh tenant, and a Page belongs to one tenant, so take the first unconnected Page.
	for _, p := range pages.Pages {
		if p.Availability == "available" && f.pageID == "" {
			f.pageID = p.PageID
		}
	}
	if f.pageID == "" {
		t.Fatalf("no unconnected mock Page left (raise MOCK_PAGES): %+v", pages.Pages)
	}
	owner.call("POST", f.path("/channels/facebook/connections"), map[string]any{"oauth_session_id": pages.OAuthSessionID, "page_ids": []string{f.pageID}}, nil, 200)
	return f
}

// onMock points a provider URL the connector built (its own view of the mock) at HEXTA_MOCK_URL.
func onMock(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	mock, err := url.Parse(mockURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Scheme, u.Host = mock.Scheme, mock.Host
	return u.String()
}

func (f fixture) path(p string) string { return "/tenants/" + f.tenantID + p }

func uniqDigits(n int) string {
	s := strings.ReplaceAll(uuid.NewString(), "-", "")
	out := []byte{'7'}
	for i := 0; len(out) < n; i++ {
		out = append(out, '0'+s[i]%10)
	}
	return string(out)
}

// session is a session (stored as a turn) of a Desk conversation: one handler, the agent's bot or one member, from
// open to close (EPIC-013 R4).
type session struct {
	ID              string  `json:"id"`
	Lifecycle       string  `json:"lifecycle"`
	HandlerKind     string  `json:"handler_kind"`
	HandlerMemberID *string `json:"handler_member_id"`
	Version         int64   `json:"version"`
	ContextRevision int64   `json:"context_revision"`
	CloseCause      string  `json:"close_cause"`
	HandoffReason   string  `json:"handoff_reason"`
	ReviewPending   bool    `json:"review_pending"`
}

// conversation is the part of a Desk conversation the scenario checks: the thread (one customer, one connection, one
// agent) with its state, and its latest session (nil when it never had one).
type conversation struct {
	Thread struct {
		ID            string `json:"id"`
		DisplayName   string `json:"display_name"`
		ExternalKey   string `json:"external_key"`
		AvatarURL     string `json:"avatar_url"`
		ConnectionID  string `json:"connection_id"`
		AgentID       string `json:"agent_id"`
		State         string `json:"state"`
		Version       int64  `json:"version"`
		WaitingReason string `json:"waiting_reason"`
		LastSeq       int64  `json:"last_seq"`
	} `json:"thread"`
	Turn *session `json:"turn"`
}

type attachment struct {
	MediaID     string `json:"media_id"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
	Filename    string `json:"filename"`
	URL         string `json:"url"`
	ThumbURL    string `json:"thumb_url"`
	PosterURL   string `json:"poster_url"`
}

type message struct {
	ID                  string       `json:"id"`
	ThreadSeq           int64        `json:"thread_seq"`
	ActorID             string       `json:"actor_id"`
	Direction           string       `json:"direction"`
	Body                string       `json:"body"`
	ContentType         string       `json:"content_type"`
	Attachments         []attachment `json:"attachments"`
	DeliveryStatus      string       `json:"delivery_status"`
	DeliveryErrorReason string       `json:"delivery_error_reason"`
}

type detail struct {
	Conversation conversation `json:"conversation"`
	Messages     []message    `json:"messages"`
	Proposals    []proposal   `json:"proposals"`
	Agent        struct {
		ID         string  `json:"id"`
		Kind       string  `json:"kind"`
		BotAgentID *string `json:"bot_agent_id"`
	} `json:"agent"`
}

// conversationFor waits until the Desk lists the conversation on the platform. External keys are hashed, and each
// scenario uses a fresh tenant with one customer per platform, so the platform prefix identifies it.
func (f fixture) conversationFor(t *testing.T, platform string) conversation {
	t.Helper()
	var found conversation
	eventually(t, platform+" conversation", 60*time.Second, func() bool {
		var page struct {
			Items []conversation `json:"items"`
		}
		f.owner.call("GET", f.path("/conversations?limit=100"), nil, &page, 200)
		for _, c := range page.Items {
			if strings.HasPrefix(c.Thread.ExternalKey, platform+":") {
				found = c
				return true
			}
		}
		return false
	})
	return found
}

func (f fixture) detail(t *testing.T, threadID string) detail {
	t.Helper()
	var d detail
	f.owner.call("GET", f.path("/conversations/"+threadID+"/messages?limit=100"), nil, &d, 200)
	return d
}

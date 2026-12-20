// Package workspace is the publishing service's client of the core-platform workspace directory (design 2026-12-10,
// section 1): workspace standing and membership over the internal HTTP API, with a short cache.
package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository"
)

const (
	// DefaultTTL is how long an answer is served without asking core again.
	DefaultTTL = 30 * time.Second
	// DefaultStale is how long a workspace status may be served after core stopped answering, so dispatch keeps
	// running while core is down. Standing and membership never use it: they fail closed.
	DefaultStale = 5 * time.Minute
)

// Client implements repository.WorkspaceDirectory over HTTP.
type Client struct {
	base  string
	token string
	http  *http.Client
	ttl   time.Duration
	stale time.Duration
	now   func() time.Time

	mu    sync.Mutex
	cache map[string]entry
}

type entry struct {
	value   json.RawMessage
	fetched time.Time
}

// NewClient returns a client of the core API at baseURL authenticating with the shared internal token.
func NewClient(baseURL, token string) (*Client, error) {
	parsed, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, errors.New("workspace directory URL must be an http(s) URL")
	}
	if len(token) < 24 {
		return nil, errors.New("workspace directory token must be at least 24 characters")
	}
	return &Client{base: parsed.String(), token: token, http: &http.Client{Timeout: 3 * time.Second}, ttl: DefaultTTL, stale: DefaultStale, now: time.Now, cache: map[string]entry{}}, nil
}

// get returns the JSON body of path, from the cache while it is fresh. When core fails, it returns the stale entry only
// if allowStale and the entry is younger than the stale limit.
func (c *Client) get(ctx context.Context, path string, query url.Values, allowStale bool) (json.RawMessage, error) {
	key := path + "?" + query.Encode()
	c.mu.Lock()
	cached, ok := c.cache[key]
	c.mu.Unlock()
	if ok && c.now().Sub(cached.fetched) < c.ttl {
		return cached.value, nil
	}
	body, err := c.fetch(ctx, path, query)
	if err != nil {
		if ok && allowStale && c.now().Sub(cached.fetched) < c.stale {
			return cached.value, nil
		}
		return nil, err
	}
	c.mu.Lock()
	c.cache[key] = entry{value: body, fetched: c.now()}
	c.mu.Unlock()
	return body, nil
}

func (c *Client) fetch(ctx context.Context, path string, query url.Values) (json.RawMessage, error) {
	target := c.base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	response, err := c.http.Do(request)
	if err != nil {
		return nil, errors.New("workspace directory unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("workspace directory answered %d", response.StatusCode)
	}
	var body json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(nil, response.Body, 1<<20)).Decode(&body); err != nil {
		return nil, errors.New("workspace directory answer is not JSON")
	}
	return body, nil
}

func unavailable(ctx context.Context) *apperrors.Error {
	return apperrors.ErrSystemError(ctx, "workspace directory unavailable")
}

func (c *Client) Scope(ctx context.Context, tenant, actor string) (bool, bool, bool, *apperrors.Error) {
	raw, err := c.get(ctx, "/api/v1/internal/v1/tenants/"+url.PathEscape(tenant)+"/scope", url.Values{"actor": {actor}}, false)
	var out struct{ Active, Member, Admin bool }
	if err != nil || json.Unmarshal(raw, &out) != nil {
		return false, false, false, unavailable(ctx)
	}
	return out.Active, out.Member, out.Admin, nil
}

func (c *Client) CurrentMembers(ctx context.Context, tenant string, users []string) ([]string, *apperrors.Error) {
	if len(users) == 0 {
		return nil, nil
	}
	sorted := append([]string(nil), users...)
	sort.Strings(sorted)
	raw, err := c.get(ctx, "/api/v1/internal/v1/tenants/"+url.PathEscape(tenant)+"/members", url.Values{"users": {strings.Join(sorted, ",")}}, false)
	var out struct{ Members []string }
	if err != nil || json.Unmarshal(raw, &out) != nil {
		return nil, unavailable(ctx)
	}
	return out.Members, nil
}

func (c *Client) TenantActive(ctx context.Context, tenant string) (bool, *apperrors.Error) {
	raw, err := c.get(ctx, "/api/v1/internal/v1/tenants/"+url.PathEscape(tenant)+"/status", nil, true)
	var out struct{ Active bool }
	if err != nil || json.Unmarshal(raw, &out) != nil {
		return false, unavailable(ctx)
	}
	return out.Active, nil
}

var _ repository.WorkspaceDirectory = (*Client)(nil)

// Package coretools is the bot service's client of core-platform's read-only catalog tools API (design 2026-12-10, bot
// runtime contracts): products, stock, SKU lookups and a conversation's orders over the internal HTTP API, answered in
// the small wire contract of packages/shared/contracts/catalogtools.
package coretools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/contracts/catalogtools"
)

// Client calls the core internal tools API with the shared bearer token. It never caches: tool answers (stock, order
// status) are read live for a customer's question.
type Client struct {
	base  string
	token string
	http  *http.Client
}

// NewClient returns a client of the core API at baseURL authenticating with the shared internal token.
func NewClient(baseURL, token string) (*Client, error) {
	parsed, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return nil, errors.New("core tools URL must be an http(s) URL")
	}
	if len(token) < 24 {
		return nil, errors.New("core tools token must be at least 24 characters")
	}
	return &Client{base: parsed.String(), token: token, http: &http.Client{Timeout: 4 * time.Second}}, nil
}

func (c *Client) get(ctx context.Context, tenant, path string, query url.Values, out any) error {
	target := c.base + "/api/v1/internal/v1/tenants/" + url.PathEscape(tenant) + "/" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	response, err := c.http.Do(request)
	if err != nil {
		return errors.New("core tools unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("core tools answered %d", response.StatusCode)
	}
	if err := json.NewDecoder(http.MaxBytesReader(nil, response.Body, 4<<20)).Decode(out); err != nil {
		return errors.New("core tools answer is not valid")
	}
	return nil
}

// Products returns one page of the tenant's products, newest first, and the tenant's total.
func (c *Client) Products(ctx context.Context, tenant string, limit, offset int) (catalogtools.ProductsPage, error) {
	var page catalogtools.ProductsPage
	err := c.get(ctx, tenant, "tools/products", url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}, &page)
	return page, err
}

// VariantStock returns the available quantity of each listed variant that has an inventory row.
func (c *Client) VariantStock(ctx context.Context, tenant string, variantIDs []string) (map[string]int, error) {
	if len(variantIDs) == 0 {
		return map[string]int{}, nil
	}
	var stock catalogtools.Stock
	if err := c.get(ctx, tenant, "tools/stock", url.Values{"variants": {strings.Join(variantIDs, ",")}}, &stock); err != nil {
		return nil, err
	}
	if stock.Stock == nil {
		stock.Stock = map[string]int{}
	}
	return stock.Stock, nil
}

// VariantBySKU returns the variant with the SKU and its product; Found is false when none is active.
func (c *Client) VariantBySKU(ctx context.Context, tenant, sku string) (catalogtools.VariantLookup, error) {
	var lookup catalogtools.VariantLookup
	err := c.get(ctx, tenant, "tools/variant", url.Values{"sku": {sku}}, &lookup)
	return lookup, err
}

// ThreadOrders returns the newest orders created from one conversation thread, as the status view.
func (c *Client) ThreadOrders(ctx context.Context, tenant, thread string, limit int) ([]catalogtools.Order, error) {
	var orders catalogtools.Orders
	if err := c.get(ctx, tenant, "tools/orders", url.Values{"thread": {thread}, "limit": {strconv.Itoa(limit)}}, &orders); err != nil {
		return nil, err
	}
	return orders.Orders, nil
}

// TenantActive reports whether the workspace exists and is active; an unknown workspace is not active.
func (c *Client) TenantActive(ctx context.Context, tenant string) (bool, error) {
	var status struct {
		Active bool `json:"active"`
	}
	if err := c.get(ctx, tenant, "status", nil, &status); err != nil {
		return false, err
	}
	return status.Active, nil
}

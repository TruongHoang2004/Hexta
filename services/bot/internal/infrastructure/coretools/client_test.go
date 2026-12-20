package coretools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/contracts/catalogtools"
	"github.com/stretchr/testify/require"
)

const token = "core-tools-token-0123456789-abcdef"

// fakeCore answers the catalog tools contract of core-platform and records the tenant of each request.
func fakeCore(t *testing.T) (*httptest.Server, *[]string) {
	t.Helper()
	var paths []string
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, body any) { _ = json.NewEncoder(w).Encode(body) }
	base := "/api/v1/internal/v1/tenants/t1/tools/"
	mux.HandleFunc(base+"products", func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		reply(w, catalogtools.ProductsPage{Total: 3, Products: []catalogtools.Product{{ID: "p1", Name: "Áo", Variants: []catalogtools.Variant{{ID: "v1", SKU: "AT-1", Price: "150000", PriceProvided: true}}}}})
	})
	mux.HandleFunc(base+"stock", func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		reply(w, catalogtools.Stock{Stock: map[string]int{"v1": 7}})
	})
	mux.HandleFunc(base+"variant", func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		if r.URL.Query().Get("sku") != "AT-1" {
			reply(w, catalogtools.VariantLookup{})
			return
		}
		reply(w, catalogtools.VariantLookup{Found: true, Variant: catalogtools.Variant{ID: "v1", SKU: "AT-1"}, ProductID: "p1", ProductName: "Áo"})
	})
	mux.HandleFunc("/api/v1/internal/v1/tenants/t1/status", func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		reply(w, map[string]bool{"active": true})
	})
	mux.HandleFunc(base+"orders", func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.RequestURI())
		reply(w, catalogtools.Orders{Orders: []catalogtools.Order{{ID: "o1", OrderNumber: "DH-1", Status: "confirmed", PaymentStatus: "paid", Total: "300000"}}})
	})
	guarded := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
	server := httptest.NewServer(guarded)
	t.Cleanup(server.Close)
	return server, &paths
}

func TestClientFollowsTheCatalogToolsContract(t *testing.T) {
	server, paths := fakeCore(t)
	client, err := NewClient(server.URL, token)
	require.NoError(t, err)
	ctx := context.Background()

	page, err := client.Products(ctx, "t1", 50, 0)
	require.NoError(t, err)
	require.EqualValues(t, 3, page.Total)
	require.Equal(t, "AT-1", page.Products[0].Variants[0].SKU)
	stock, err := client.VariantStock(ctx, "t1", []string{"v1"})
	require.NoError(t, err)
	require.Equal(t, map[string]int{"v1": 7}, stock)
	empty, err := client.VariantStock(ctx, "t1", nil)
	require.NoError(t, err)
	require.Empty(t, empty, "no variants, no call")
	found, err := client.VariantBySKU(ctx, "t1", "AT-1")
	require.NoError(t, err)
	require.True(t, found.Found)
	missing, err := client.VariantBySKU(ctx, "t1", "NOPE")
	require.NoError(t, err)
	require.False(t, missing.Found)
	orders, err := client.ThreadOrders(ctx, "t1", "thread-1", 5)
	require.NoError(t, err)
	require.Equal(t, "DH-1", orders[0].OrderNumber)
	active, err := client.TenantActive(ctx, "t1")
	require.NoError(t, err)
	require.True(t, active)
	require.Len(t, *paths, 6, "every answer is read live, nothing is cached")
}

func TestClientRefusesWeakConfigAndAWrongToken(t *testing.T) {
	server, _ := fakeCore(t)
	_, err := NewClient(server.URL, "short")
	require.Error(t, err)
	_, err = NewClient("ftp://core", token)
	require.Error(t, err)
	_, err = NewClient("http://user:pass@core", token)
	require.Error(t, err)
	bad, err := NewClient(server.URL, "another-token-that-is-long-enough-0")
	require.NoError(t, err)
	_, err = bad.Products(context.Background(), "t1", 10, 0)
	require.Error(t, err, "a refused request is an error, never an empty catalog")
	// A tenant the contract does not know answers 404, also an error.
	good, err := NewClient(server.URL, token)
	require.NoError(t, err)
	_, err = good.Products(context.Background(), "unknown", 10, 0)
	require.Error(t, err)
}

func TestClientReportsAnUnavailableCore(t *testing.T) {
	server, _ := fakeCore(t)
	client, err := NewClient(server.URL, token)
	require.NoError(t, err)
	server.Close()
	_, err = client.ThreadOrders(context.Background(), "t1", "thread-1", 5)
	require.Error(t, err)
}

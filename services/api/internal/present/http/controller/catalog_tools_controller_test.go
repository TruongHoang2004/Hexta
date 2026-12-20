package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/contracts/catalogtools"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

const toolsToken = "catalog-tools-token-0123456789-abcd"

// The catalog tools API answers from the wire contract only: products and variants without costs, stock, a lookup by
// SKU, and a conversation's orders as status facts; every answer is scoped to the route's tenant and needs the token.
func TestCatalogToolsServeTheSmallContractPerTenant(t *testing.T) {
	db := testutil.Database(t)
	tenant, other, thread, otherThread := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	productID, variantID, otherVariant := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, row := range []any{
		&model.Tenant{ID: tenant, Name: "T", Slug: tenant, OwnerID: "owner", Status: model.TenantStatusActive},
		&model.Tenant{ID: other, Name: "O", Slug: other, OwnerID: "owner", Status: model.TenantStatusActive},
		&model.Product{ID: productID, TenantID: tenant, Name: "Áo thun", Category: "Áo", Description: "Cotton", Status: model.ProductStatusActive},
		&model.ProductVariant{ID: variantID, TenantID: tenant, ProductID: productID, SKU: "AT-1", VariantName: "M", Price: decimal.NewFromInt(150000), CostPrice: decimal.NewFromInt(90000), PriceProvided: true},
		&model.Product{ID: uuid.NewString(), TenantID: other, Name: "Khác", Status: model.ProductStatusActive},
		&model.InventoryItem{ID: uuid.NewString(), TenantID: tenant, VariantID: variantID, OnHandQty: 9, ReservedQty: 2, AvailableQty: 7},
		&model.Order{ID: uuid.NewString(), TenantID: tenant, OrderNumber: "DH-1", Status: model.OrderStatusConfirmed, PaymentStatus: model.PaymentStatusPaid,
			TotalAmount: decimal.NewFromInt(300000), Source: model.OrderSourceWebForm, DeliveryAddress: "12 Lê Lợi", MessagingThreadID: &thread},
		&model.Order{ID: uuid.NewString(), TenantID: tenant, OrderNumber: "DH-2", Status: model.OrderStatusConfirmed, PaymentStatus: model.PaymentStatusPaid,
			TotalAmount: decimal.NewFromInt(900000), Source: model.OrderSourceWebForm, DeliveryAddress: "secret street", MessagingThreadID: &otherThread},
	} {
		require.NoError(t, db.Create(row).Error)
	}
	_ = otherVariant

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	workspace := NewWorkspaceDirectoryController(repository.NewCoreWorkspaceDirectory(db), toolsToken)
	tools := NewCatalogToolsController(repository.NewSalesRepository(db))
	group := engine.Group("/api/v1/internal/v1/tenants/:tenantID", workspace.RequireToken())
	group.GET("/tools/products", tools.Products)
	group.GET("/tools/stock", tools.Stock)
	group.GET("/tools/variant", tools.Variant)
	group.GET("/tools/orders", tools.Orders)

	get := func(path, auth string) (int, []byte) {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/internal/v1/tenants/"+tenant+"/tools/"+path, nil)
		if auth != "" {
			request.Header.Set("Authorization", "Bearer "+auth)
		}
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		return recorder.Code, recorder.Body.Bytes()
	}

	code, _ := get("products", "")
	require.Equal(t, 401, code, "no token, no answer")
	code, _ = get("products", "wrong-token-wrong-token-wrong-0")
	require.Equal(t, 401, code)

	code, body := get("products", toolsToken)
	require.Equal(t, 200, code)
	var page catalogtools.ProductsPage
	require.NoError(t, json.Unmarshal(body, &page))
	require.EqualValues(t, 1, page.Total, "only this tenant's catalog")
	require.Len(t, page.Products, 1)
	require.Equal(t, "Áo thun", page.Products[0].Name)
	require.Equal(t, "150000", page.Products[0].Variants[0].Price)
	require.False(t, strings.Contains(string(body), "cost"), "costs never leave core")
	require.False(t, strings.Contains(string(body), "90000"))

	code, body = get("stock?variants="+variantID, toolsToken)
	require.Equal(t, 200, code)
	var stock catalogtools.Stock
	require.NoError(t, json.Unmarshal(body, &stock))
	require.Equal(t, map[string]int{variantID: 7}, stock.Stock)
	code, _ = get("stock", toolsToken)
	require.Equal(t, 400, code)

	code, body = get("variant?sku=AT-1", toolsToken)
	require.Equal(t, 200, code)
	var found catalogtools.VariantLookup
	require.NoError(t, json.Unmarshal(body, &found))
	require.True(t, found.Found)
	require.Equal(t, "Áo thun", found.ProductName)
	_, body = get("variant?sku=NOPE", toolsToken)
	var missing catalogtools.VariantLookup
	require.NoError(t, json.Unmarshal(body, &missing))
	require.False(t, missing.Found)

	code, body = get("orders?thread="+thread, toolsToken)
	require.Equal(t, 200, code)
	var orders catalogtools.Orders
	require.NoError(t, json.Unmarshal(body, &orders))
	require.Len(t, orders.Orders, 1)
	require.Equal(t, "DH-1", orders.Orders[0].OrderNumber)
	require.Equal(t, "300000", orders.Orders[0].Total)
	require.False(t, strings.Contains(string(body), "Lê Lợi"), "no address, customer or notes in the order view")
	require.False(t, strings.Contains(string(body), "secret street"), "another conversation's order is not visible")
	code, _ = get("orders", toolsToken)
	require.Equal(t, 400, code)
}

package controller

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/TruongHoang2004/Hexta/packages/shared/contracts/catalogtools"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/gin-gonic/gin"
)

// CatalogToolsSource is what the catalog tools API reads: the read-only lookups behind the bot's live tools.
type CatalogToolsSource interface {
	Products(ctx context.Context, tenant string, limit, offset int) ([]model.Product, int64, *apperrors.Error)
	VariantStock(ctx context.Context, tenant string, variantIDs []string) (map[string]int, *apperrors.Error)
	VariantBySKU(ctx context.Context, tenant, sku string) (*model.ProductVariant, *model.Product, *apperrors.Error)
	ThreadOrders(ctx context.Context, tenant, thread string, limit int) ([]model.Order, *apperrors.Error)
}

const (
	catalogToolsMaxProducts = 200
	catalogToolsMaxOrders   = 20
	catalogToolsMaxVariants = 100
	catalogToolsMaxText     = 128
)

// CatalogToolsController is the read-only core API the bot runtime calls for products, stock and a conversation's
// orders (design 2026-12-10, bot contracts). It sits behind the workspace directory's internal token, is tenant scoped
// by the route, and returns only the small wire contract of packages/shared/contracts/catalogtools.
type CatalogToolsController struct{ source CatalogToolsSource }

func NewCatalogToolsController(source CatalogToolsSource) *CatalogToolsController {
	return &CatalogToolsController{source: source}
}

func toolVariant(v model.ProductVariant) catalogtools.Variant {
	return catalogtools.Variant{ID: v.ID, SKU: v.SKU, Name: v.VariantName, Price: v.Price.String(), PriceProvided: v.PriceProvided}
}

func toolProduct(p model.Product) catalogtools.Product {
	result := catalogtools.Product{ID: p.ID, Name: p.Name, Category: p.Category, Description: p.Description, Variants: make([]catalogtools.Variant, len(p.Variants))}
	for i, variant := range p.Variants {
		result.Variants[i] = toolVariant(variant)
	}
	return result
}

func queryInt(c *gin.Context, key string, def, min, max int) int {
	value, err := strconv.Atoi(c.Query(key))
	if err != nil || value < min {
		return def
	}
	if value > max {
		return max
	}
	return value
}

func toolFailure(c *gin.Context, err *apperrors.Error) {
	c.JSON(err.GetHttpStatus(), gin.H{"code": "ERROR"})
}

// Products answers GET .../tools/products?limit=&offset=.
func (ctrl *CatalogToolsController) Products(c *gin.Context) {
	products, total, err := ctrl.source.Products(c.Request.Context(), c.Param("tenantID"), queryInt(c, "limit", 50, 1, catalogToolsMaxProducts), queryInt(c, "offset", 0, 0, 1_000_000))
	if err != nil {
		toolFailure(c, err)
		return
	}
	page := catalogtools.ProductsPage{Products: make([]catalogtools.Product, len(products)), Total: total}
	for i, product := range products {
		page.Products[i] = toolProduct(product)
	}
	c.JSON(http.StatusOK, page)
}

// Stock answers GET .../tools/stock?variants=a,b.
func (ctrl *CatalogToolsController) Stock(c *gin.Context) {
	ids := splitUsers(c.Query("variants"))
	if len(ids) == 0 || len(ids) > catalogToolsMaxVariants {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST"})
		return
	}
	stock, err := ctrl.source.VariantStock(c.Request.Context(), c.Param("tenantID"), ids)
	if err != nil {
		toolFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, catalogtools.Stock{Stock: stock})
}

// Variant answers GET .../tools/variant?sku=.
func (ctrl *CatalogToolsController) Variant(c *gin.Context) {
	sku := strings.TrimSpace(c.Query("sku"))
	if sku == "" || len(sku) > catalogToolsMaxText {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST"})
		return
	}
	variant, product, err := ctrl.source.VariantBySKU(c.Request.Context(), c.Param("tenantID"), sku)
	if err != nil {
		toolFailure(c, err)
		return
	}
	if variant == nil || product == nil {
		c.JSON(http.StatusOK, catalogtools.VariantLookup{})
		return
	}
	c.JSON(http.StatusOK, catalogtools.VariantLookup{Found: true, Variant: toolVariant(*variant), ProductID: product.ID, ProductName: product.Name})
}

// Orders answers GET .../tools/orders?thread=&limit=: the newest orders created from one conversation thread, as the
// status view only. The bot gets the thread from its own run decision, never from the model.
func (ctrl *CatalogToolsController) Orders(c *gin.Context) {
	thread := strings.TrimSpace(c.Query("thread"))
	if thread == "" || len(thread) > 36 {
		c.JSON(http.StatusBadRequest, gin.H{"code": "BAD_REQUEST"})
		return
	}
	orders, err := ctrl.source.ThreadOrders(c.Request.Context(), c.Param("tenantID"), thread, queryInt(c, "limit", 5, 1, catalogToolsMaxOrders))
	if err != nil {
		toolFailure(c, err)
		return
	}
	result := catalogtools.Orders{Orders: make([]catalogtools.Order, len(orders))}
	for i, order := range orders {
		result.Orders[i] = catalogtools.Order{ID: order.ID, OrderNumber: order.OrderNumber, Status: string(order.Status), PaymentStatus: string(order.PaymentStatus),
			Total: order.TotalAmount.String(), CreatedDate: order.CreatedAt.Format("2006-01-02")}
	}
	c.JSON(http.StatusOK, result)
}

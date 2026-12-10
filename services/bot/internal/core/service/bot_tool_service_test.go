package service

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/contracts/catalogtools"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/bot/internal/core/types"
)

type toolDecisions map[string]*types.BotDecision

func (d toolDecisions) BotDecision(_ context.Context, tenant, id string) (*types.BotDecision, *apperrors.Error) {
	if row := d[id]; row != nil && row.TenantID == tenant {
		return row, nil
	}
	return nil, nil
}

// toolCatalog stands for core-platform's catalog tools API.
type toolCatalog struct {
	tenant   string
	active   bool
	products map[string][]catalogtools.Product // by tenant
	stock    map[string]int
	orders   map[string][]catalogtools.Order // by conversation thread
	down     bool
}

var errDown = errors.New("down")

func (c *toolCatalog) TenantActive(_ context.Context, tenant string) (bool, error) {
	if c.down {
		return false, errDown
	}
	return tenant == c.tenant && c.active, nil
}

func (c *toolCatalog) Products(_ context.Context, tenant string, limit, _ int) (catalogtools.ProductsPage, error) {
	if c.down {
		return catalogtools.ProductsPage{}, errDown
	}
	rows := []catalogtools.Product{}
	for _, p := range c.products[tenant] {
		if len(rows) < limit {
			rows = append(rows, p)
		}
	}
	return catalogtools.ProductsPage{Products: rows, Total: int64(len(rows))}, nil
}

func (c *toolCatalog) VariantStock(_ context.Context, _ string, ids []string) (map[string]int, error) {
	if c.down {
		return nil, errDown
	}
	out := map[string]int{}
	for _, id := range ids {
		if qty, ok := c.stock[id]; ok {
			out[id] = qty
		}
	}
	return out, nil
}

func (c *toolCatalog) VariantBySKU(_ context.Context, tenant, sku string) (catalogtools.VariantLookup, error) {
	if c.down {
		return catalogtools.VariantLookup{}, errDown
	}
	for _, p := range c.products[tenant] {
		for _, v := range p.Variants {
			if v.SKU == sku {
				return catalogtools.VariantLookup{Found: true, Variant: v, ProductID: p.ID, ProductName: p.Name}, nil
			}
		}
	}
	return catalogtools.VariantLookup{}, nil
}

func (c *toolCatalog) ThreadOrders(_ context.Context, _, thread string, limit int) ([]catalogtools.Order, error) {
	if c.down {
		return nil, errDown
	}
	rows := []catalogtools.Order{}
	for _, order := range c.orders[thread] {
		if len(rows) < limit {
			rows = append(rows, order)
		}
	}
	return rows, nil
}

const (
	toolTenant      = "11111111-1111-1111-1111-111111111111"
	toolOtherTenant = "22222222-2222-2222-2222-222222222222"
	toolRun         = "33333333-3333-3333-3333-333333333333"
)

func newToolFixture() (*BotToolService, toolDecisions, *toolCatalog) {
	decisions := toolDecisions{toolRun: {ID: toolRun, TenantID: toolTenant, ThreadID: "thread-1", Mode: types.BotDecisionAct, Status: types.BotDecisionWaiting}}
	catalog := &toolCatalog{
		tenant: toolTenant, active: true,
		products: map[string][]catalogtools.Product{
			toolTenant: {
				{ID: "p1", Name: "Áo thun basic", Category: "Áo", Description: "Cotton 100%", Variants: []catalogtools.Variant{
					{ID: "v1", SKU: "AT-M", Name: "Size M", Price: "150000", PriceProvided: true},
					{ID: "v2", SKU: "AT-L", Name: "Size L", Price: "160000"},
				}},
				{ID: "p2", Name: "Giày sneaker trắng", Variants: []catalogtools.Variant{{ID: "v3", SKU: "GS-41", Name: "41", Price: "500000", PriceProvided: true}}},
			},
			toolOtherTenant: {{ID: "p3", Name: "Áo thun đối thủ", Variants: []catalogtools.Variant{{ID: "v4", SKU: "X", Name: "M"}}}},
		},
		stock: map[string]int{"v1": 7, "v3": 0},
		orders: map[string][]catalogtools.Order{
			"thread-1": {
				{ID: "o2", OrderNumber: "DH002", Status: "draft", PaymentStatus: "unpaid", Total: "150000", CreatedDate: "2026-12-02"},
				{ID: "o1", OrderNumber: "DH001", Status: "confirmed", PaymentStatus: "unpaid", Total: "310000", CreatedDate: "2026-12-01"},
			},
			// Another customer's conversation in the same tenant.
			"thread-2": {{ID: "o9", OrderNumber: "DH009", Status: "confirmed", Total: "999000"}},
		},
	}
	return NewBotToolService(decisions, catalog), decisions, catalog
}

func TestBotToolSearchProductsFoldsAccentsAndBoundsResult(t *testing.T) {
	tools, _, _ := newToolFixture()
	result, err := tools.Execute(context.Background(), toolTenant, toolRun, BotToolSearchProducts, `{"query":"ao thun size m"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 1 || result.Records[0].ID != "tool:product:p1" {
		t.Fatalf("records = %+v", result.Records)
	}
	attrs := result.Records[0].Attributes
	want := map[string]string{"sku_1": "AT-M", "variant_1": "Size M", "price_1": "150000", "stock_1": "7", "sku_2": "AT-L", "variant_2": "Size L"}
	for k, v := range want {
		if attrs[k] != v {
			t.Fatalf("attribute %s = %q, want %q (%v)", k, attrs[k], v, attrs)
		}
	}
	// No price without price_provided, no stock without an inventory row.
	for _, k := range []string{"price_2", "stock_2"} {
		if _, ok := attrs[k]; ok {
			t.Fatalf("unexpected %s in %v", k, attrs)
		}
	}
}

func TestBotToolGetStockAndOrderStatusExposeNoPrivateFields(t *testing.T) {
	tools, _, _ := newToolFixture()
	result, err := tools.Execute(context.Background(), toolTenant, toolRun, BotToolGetStock, `{"sku":"GS-41"}`)
	if err != nil || len(result.Records) != 1 || result.Records[0].Attributes["stock"] != "0" || result.Records[0].Attributes["price"] != "500000" {
		t.Fatalf("stock = %+v, %v", result, err)
	}
	result, err = tools.Execute(context.Background(), toolTenant, toolRun, BotToolOrderStatus, `{"order_number":"#DH001"}`)
	if err != nil || len(result.Records) != 1 {
		t.Fatalf("order = %+v, %v", result, err)
	}
	record := result.Records[0]
	if record.Attributes["status"] != "confirmed" || record.Attributes["payment_status"] != "unpaid" || record.Attributes["total"] != "310000" {
		t.Fatalf("order attributes = %v", record.Attributes)
	}
	// Without a number: this conversation's own orders, newest first.
	result, err = tools.Execute(context.Background(), toolTenant, toolRun, BotToolOrderStatus, `{}`)
	if err != nil || len(result.Records) != 2 || result.Records[0].ID != "tool:order:o2" || result.Records[1].ID != "tool:order:o1" {
		t.Fatalf("conversation orders = %+v, %v", result, err)
	}
	// Unknown SKU or order, or another customer's order number: an empty result, not an error.
	for _, c := range []struct{ tool, args string }{{BotToolGetStock, `{"sku":"none"}`}, {BotToolOrderStatus, `{"order_number":"none"}`}, {BotToolOrderStatus, `{"order_number":"DH009"}`}} {
		if result, err := tools.Execute(context.Background(), toolTenant, toolRun, c.tool, c.args); err != nil || len(result.Records) != 0 {
			t.Fatalf("%s unknown = %+v, %v", c.tool, result, err)
		}
	}
}

func TestBotToolTenantIsolation(t *testing.T) {
	tools, _, _ := newToolFixture()
	result, err := tools.Execute(context.Background(), toolTenant, toolRun, BotToolSearchProducts, `{"query":"doi thu"}`)
	if err != nil || len(result.Records) != 0 {
		t.Fatalf("other tenant's product returned: %+v, %v", result, err)
	}
	if result, err := tools.Execute(context.Background(), toolTenant, toolRun, BotToolGetStock, `{"sku":"X"}`); err != nil || len(result.Records) != 0 {
		t.Fatalf("other tenant's SKU returned: %+v, %v", result, err)
	}
	// Identity arguments from the model are rejected: the tenant and the customer come from the run only.
	for _, args := range []string{`{"phone":"0901234567"}`, `{"customer_id":"c1"}`, `{"thread_id":"thread-2"}`} {
		if _, err := tools.Execute(context.Background(), toolTenant, toolRun, BotToolOrderStatus, args); err == nil || err.HTTPStatus != http.StatusBadRequest {
			t.Fatalf("%s accepted: %v", args, err)
		}
	}
	// The run belongs to toolTenant: asking for another tenant with it is refused.
	if _, err := tools.Execute(context.Background(), toolOtherTenant, toolRun, BotToolSearchProducts, `{"query":"ao"}`); err == nil || err.HTTPStatus != http.StatusForbidden {
		t.Fatalf("cross-tenant run = %v", err)
	}
}

func TestBotToolAuthorizesRunAndRejectsBadArguments(t *testing.T) {
	tools, decisions, catalog := newToolFixture()
	ctx := context.Background()
	call := func(tool, args string) int {
		_, err := tools.Execute(ctx, toolTenant, toolRun, tool, args)
		if err == nil {
			return http.StatusOK
		}
		return err.HTTPStatus
	}
	for name, args := range map[string]string{
		"unknown field": `{"query":"ao","tenant_id":"x"}`, "empty": `{"query":"  "}`, "not json": `ao`,
		"two values": `{"query":"ao"}{}`, "too long": `{"query":"` + strings.Repeat("a", 201) + `"}`,
		"oversized": `{"query":"` + strings.Repeat("a", 3000) + `"}`,
	} {
		if code := call(BotToolSearchProducts, args); code != http.StatusBadRequest {
			t.Fatalf("%s: status %d", name, code)
		}
	}
	if code := call("send_message", `{}`); code != http.StatusBadRequest {
		t.Fatalf("unknown tool: status %d", code)
	}
	decisions[toolRun].Status = "done"
	if code := call(BotToolSearchProducts, `{"query":"ao"}`); code != http.StatusForbidden {
		t.Fatalf("finished run: status %d", code)
	}
	decisions[toolRun].Status, decisions[toolRun].Mode = types.BotDecisionWaiting, "shadow"
	if code := call(BotToolSearchProducts, `{"query":"ao"}`); code != http.StatusForbidden {
		t.Fatalf("shadow run: status %d", code)
	}
	decisions[toolRun].Mode = types.BotDecisionAct
	catalog.active = false
	if code := call(BotToolSearchProducts, `{"query":"ao"}`); code != http.StatusForbidden {
		t.Fatalf("inactive tenant: status %d", code)
	}
	if _, err := tools.Execute(ctx, toolTenant, "44444444-4444-4444-4444-444444444444", BotToolSearchProducts, `{"query":"ao"}`); err == nil || err.HTTPStatus != http.StatusForbidden {
		t.Fatalf("unknown run = %v", err)
	}
}

// When core-platform cannot be reached a tool fails; it never answers as if the catalog were empty.
func TestBotToolFailsWhenCoreIsDown(t *testing.T) {
	tools, _, catalog := newToolFixture()
	catalog.down = true
	for _, c := range []struct{ tool, args string }{{BotToolSearchProducts, `{"query":"ao"}`}, {BotToolGetStock, `{"sku":"AT-M"}`}, {BotToolOrderStatus, `{}`}} {
		result, err := tools.Execute(context.Background(), toolTenant, toolRun, c.tool, c.args)
		if err == nil || result != nil {
			t.Fatalf("%s with core down = %+v, %v", c.tool, result, err)
		}
	}
}

func TestFoldSearch(t *testing.T) {
	if got := foldSearch("Giày  ĐỎ, size-41!"); got != "giay do size 41" {
		t.Fatalf("foldSearch = %q", got)
	}
}

type stubPolicies struct {
	policy *types.ToolPolicy
	err    *apperrors.Error
	asked  []string
}

func (s *stubPolicies) ToolPolicy(_ context.Context, _, botAgent string) (*types.ToolPolicy, *apperrors.Error) {
	s.asked = append(s.asked, botAgent)
	return s.policy, s.err
}

// A playbook can turn live tools off for its bot; the service refuses them whatever the model asks.
func TestBotToolServiceRefusesToolsTheBotPlaybookTurnsOff(t *testing.T) {
	tools, decisions, _ := newToolFixture()
	decisions[toolRun].BotAgentID = "bot-agent"
	policies := &stubPolicies{policy: &types.ToolPolicy{DisabledTools: []string{BotToolGetStock}}}
	tools.UsePlaybooks(policies)
	ctx := context.Background()

	_, err := tools.Execute(ctx, toolTenant, toolRun, BotToolGetStock, `{"sku":"AT-M"}`)
	if err == nil || err.HTTPStatus != http.StatusForbidden {
		t.Fatalf("disabled tool = %v", err)
	}
	if result, err := tools.Execute(ctx, toolTenant, toolRun, BotToolSearchProducts, `{"query":"ao thun"}`); err != nil || len(result.Records) == 0 {
		t.Fatalf("other tools still work: %+v %v", result, err)
	}
	if len(policies.asked) != 2 || policies.asked[0] != "bot-agent" {
		t.Fatalf("the decision's bot agent is read: %v", policies.asked)
	}
	// No published playbook: nothing is disabled; a failed read fails the call.
	policies.policy = nil
	if _, err := tools.Execute(ctx, toolTenant, toolRun, BotToolGetStock, `{"sku":"AT-M"}`); err != nil {
		t.Fatalf("without a playbook every tool works: %v", err)
	}
	policies.err = apperrors.ErrSystemError(ctx, "read failed")
	if _, err := tools.Execute(ctx, toolTenant, toolRun, BotToolGetStock, `{"sku":"AT-M"}`); err == nil {
		t.Fatal("a failed playbook read must fail the tool call, never allow it")
	}
}

func TestBotToolSearchProductsKeepsToTheBotKnowledgeScope(t *testing.T) {
	tools, decisions, _ := newToolFixture()
	decisions[toolRun].BotAgentID = "bot-agent"
	tools.UsePlaybooks(&stubPolicies{policy: &types.ToolPolicy{KnowledgeTags: []string{"Giày"}}})
	ctx := context.Background()
	// "Áo thun basic" is in category Áo, outside the scope; the uncategorized sneaker is shared.
	result, err := tools.Execute(ctx, toolTenant, toolRun, BotToolSearchProducts, `{"query":"ao thun"}`)
	if err != nil || len(result.Records) != 0 {
		t.Fatalf("out-of-scope product returned: %+v %v", result, err)
	}
	result, err = tools.Execute(ctx, toolTenant, toolRun, BotToolSearchProducts, `{"query":"giay sneaker"}`)
	if err != nil || len(result.Records) != 1 || result.Records[0].ID != "tool:product:p2" {
		t.Fatalf("uncategorized product is shared: %+v %v", result, err)
	}
}

package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/shopspring/decimal"
)

type toolDecisions map[string]*types.BotDecision

func (d toolDecisions) BotDecision(_ context.Context, tenant, id string) (*types.BotDecision, *apperrors.Error) {
	if row := d[id]; row != nil && row.TenantID == tenant {
		return row, nil
	}
	return nil, nil
}

type toolCatalog struct {
	tenant   model.Tenant
	products []model.Product
	stock    map[string]int
	orders   map[string][]model.Order // by conversation thread
}

func (c *toolCatalog) Tenant(_ context.Context, tenant string) (*model.Tenant, *apperrors.Error) {
	if c.tenant.ID != tenant {
		return nil, nil
	}
	return &c.tenant, nil
}

func (c *toolCatalog) Products(_ context.Context, tenant string, limit, _ int) ([]model.Product, int64, *apperrors.Error) {
	rows := []model.Product{}
	for _, p := range c.products {
		if p.TenantID == tenant && len(rows) < limit {
			rows = append(rows, p)
		}
	}
	return rows, int64(len(rows)), nil
}

func (c *toolCatalog) VariantStock(_ context.Context, _ string, ids []string) (map[string]int, *apperrors.Error) {
	out := map[string]int{}
	for _, id := range ids {
		if qty, ok := c.stock[id]; ok {
			out[id] = qty
		}
	}
	return out, nil
}

func (c *toolCatalog) VariantBySKU(_ context.Context, tenant, sku string) (*model.ProductVariant, *model.Product, *apperrors.Error) {
	for i := range c.products {
		for j := range c.products[i].Variants {
			if c.products[i].TenantID == tenant && c.products[i].Variants[j].SKU == sku {
				return &c.products[i].Variants[j], &c.products[i], nil
			}
		}
	}
	return nil, nil, nil
}

func (c *toolCatalog) ThreadOrders(_ context.Context, tenant, thread string, limit int) ([]model.Order, *apperrors.Error) {
	rows := []model.Order{}
	for _, order := range c.orders[thread] {
		if order.TenantID == tenant && len(rows) < limit {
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
		tenant: model.Tenant{ID: toolTenant, Status: model.TenantStatusActive},
		products: []model.Product{
			{ID: "p1", TenantID: toolTenant, Name: "Áo thun basic", Category: "Áo", Description: "Cotton 100%", Variants: []model.ProductVariant{
				{ID: "v1", SKU: "AT-M", VariantName: "Size M", Price: decimal.NewFromInt(150000), PriceProvided: true, CostPrice: decimal.NewFromInt(90000)},
				{ID: "v2", SKU: "AT-L", VariantName: "Size L", Price: decimal.NewFromInt(160000)},
			}},
			{ID: "p2", TenantID: toolTenant, Name: "Giày sneaker trắng", Variants: []model.ProductVariant{{ID: "v3", SKU: "GS-41", VariantName: "41", Price: decimal.NewFromInt(500000), PriceProvided: true}}},
			{ID: "p3", TenantID: toolOtherTenant, Name: "Áo thun đối thủ", Variants: []model.ProductVariant{{ID: "v4", SKU: "X", VariantName: "M"}}},
		},
		stock: map[string]int{"v1": 7, "v3": 0},
		orders: map[string][]model.Order{
			"thread-1": {
				{ID: "o2", TenantID: toolTenant, OrderNumber: "DH002", Status: model.OrderStatusDraft, PaymentStatus: model.PaymentStatusUnpaid,
					TotalAmount: decimal.NewFromInt(150000), CreatedAt: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC)},
				{ID: "o1", TenantID: toolTenant, OrderNumber: "DH001", Status: model.OrderStatusConfirmed,
					PaymentStatus: model.PaymentStatusUnpaid, TotalAmount: decimal.NewFromInt(310000), DeliveryAddress: "12 Lê Lợi",
					Notes: "gọi 0901234567", CreatedAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)},
			},
			// Another customer's conversation in the same tenant.
			"thread-2": {{ID: "o9", TenantID: toolTenant, OrderNumber: "DH009", Status: model.OrderStatusConfirmed, TotalAmount: decimal.NewFromInt(999000)}},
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
	// No price without price_provided, no stock without an inventory row, never the cost price.
	for _, k := range []string{"price_2", "stock_2"} {
		if _, ok := attrs[k]; ok {
			t.Fatalf("unexpected %s in %v", k, attrs)
		}
	}
	for _, v := range attrs {
		if v == "90000" {
			t.Fatal("cost price leaked")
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
	all := record.Title + record.Text + strings.Join(func() []string {
		values := []string{}
		for _, v := range record.Attributes {
			values = append(values, v)
		}
		return values
	}(), " ")
	if strings.Contains(all, "Lê Lợi") || strings.Contains(all, "0901234567") {
		t.Fatalf("private order fields leaked: %q", all)
	}
	// Without a number: this conversation's own orders, newest first.
	result, err = tools.Execute(context.Background(), toolTenant, toolRun, BotToolOrderStatus, `{}`)
	if err != nil || len(result.Records) != 2 || result.Records[0].ID != "tool:order:o2" || result.Records[1].ID != "tool:order:o1" {
		t.Fatalf("conversation orders = %+v, %v", result, err)
	}
	// Unknown SKU or order, or another customer's order number: an empty result, not an error.
	for tool, args := range map[string]string{BotToolGetStock: `{"sku":"none"}`, BotToolOrderStatus: `{"order_number":"none"}`, BotToolOrderStatus + " ": `{"order_number":"DH009"}`} {
		tool = strings.TrimSpace(tool)
		if result, err := tools.Execute(context.Background(), toolTenant, toolRun, tool, args); err != nil || len(result.Records) != 0 {
			t.Fatalf("%s unknown = %+v, %v", tool, result, err)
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
	catalog.tenant.Status = "suspended"
	if code := call(BotToolSearchProducts, `{"query":"ao"}`); code != http.StatusForbidden {
		t.Fatalf("inactive tenant: status %d", code)
	}
	if _, err := tools.Execute(ctx, toolTenant, "44444444-4444-4444-4444-444444444444", BotToolSearchProducts, `{"query":"ao"}`); err == nil || err.HTTPStatus != http.StatusForbidden {
		t.Fatalf("unknown run = %v", err)
	}
}

func TestFoldSearch(t *testing.T) {
	if got := foldSearch("Giày  ĐỎ, size-41!"); got != "giay do size 41" {
		t.Fatalf("foldSearch = %q", got)
	}
}

func TestSafeCitationsAcceptsOnlyKnownToolRecords(t *testing.T) {
	got := safeCitations([]string{"tool:product:p1", "tool:order:o-1", "tool:stock:v1", "tool:product:", "tool:product:a:b", "tool:document:d1", "tool:product:p1", "tool:", "tool"})
	want := []string{"tool:product:p1", "tool:order:o-1"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("safeCitations = %v, want %v", got, want)
	}
}

// A playbook can turn live tools off for its bot (tenant bot customization P4); Go refuses them whatever the model asks.
func TestBotToolServiceRefusesToolsTheBotPlaybookTurnsOff(t *testing.T) {
	tools, decisions, _ := newToolFixture()
	decisions[toolRun].BotAgentID = "bot-agent"
	playbooks := &stubPlaybookContent{content: &types.PlaybookContent{DisabledTools: []string{BotToolGetStock}}}
	tools.UsePlaybooks(playbooks)
	ctx := context.Background()

	_, err := tools.Execute(ctx, toolTenant, toolRun, BotToolGetStock, `{"sku":"AT-M"}`)
	requirePlainStatus(t, "disabled tool", err, http.StatusForbidden)
	if result, err := tools.Execute(ctx, toolTenant, toolRun, BotToolSearchProducts, `{"query":"ao thun"}`); err != nil || len(result.Records) == 0 {
		t.Fatalf("other tools still work: %+v %v", result, err)
	}
	if len(playbooks.asked) != 2 || playbooks.asked[0] != "bot-agent" {
		t.Fatalf("the decision's bot agent is read: %v", playbooks.asked)
	}
	// No published playbook, or a read failure the other way: nothing is disabled; a failed read fails the call.
	playbooks.content = nil
	if _, err := tools.Execute(ctx, toolTenant, toolRun, BotToolGetStock, `{"sku":"AT-M"}`); err != nil {
		t.Fatalf("without a playbook every tool works: %v", err)
	}
	playbooks.err = apperrors.ErrSystemError(ctx, "read failed")
	if _, err := tools.Execute(ctx, toolTenant, toolRun, BotToolGetStock, `{"sku":"AT-M"}`); err == nil {
		t.Fatal("a failed playbook read must fail the tool call, never allow it")
	}
}

type stubPlaybookContent struct {
	content *types.PlaybookContent
	err     *apperrors.Error
	asked   []string
}

func (s *stubPlaybookContent) BotPlaybook(_ context.Context, _, botAgent string) (*types.PlaybookContent, *apperrors.Error) {
	s.asked = append(s.asked, botAgent)
	return s.content, s.err
}

func TestPlaybookDisabledToolsValidation(t *testing.T) {
	content := types.PlaybookContent{SchemaVersion: 1, DisabledTools: []string{" get_stock ", "get_stock", "search_products"}}
	out, problem := content.Normalize()
	if problem != nil || len(out.DisabledTools) != 2 || out.DisabledTools[0] != "get_stock" || out.DisabledTools[1] != "search_products" {
		t.Fatalf("normalized: %+v %v", out.DisabledTools, problem)
	}
	if !out.ToolDisabled("get_stock") || out.ToolDisabled("get_order_status") {
		t.Fatal("ToolDisabled")
	}
	var none *types.PlaybookContent
	if none.ToolDisabled("get_stock") {
		t.Fatal("a bot without a playbook disables nothing")
	}
	if _, problem := (types.PlaybookContent{SchemaVersion: 1, DisabledTools: []string{"drop_table"}}).Normalize(); problem == nil {
		t.Fatal("unknown tool names are rejected")
	}
	// Disabled tools reach the AI run request.
	router := NewReplyRouterService(noHistory{}, nil, stubInstructions{}, &fakeAI{})
	request, err := router.aiRequest(context.Background(), types.ReplyProposal{TenantID: "t", TurnID: "u"}, types.MessagingMessage{ID: "m", Body: "hi"}, nil, replyStyle{playbook: &out})
	if err != nil || len(request.DisabledTools) != 2 || request.DisabledTools[0] != "get_stock" {
		t.Fatalf("request: %+v %v", request.DisabledTools, err)
	}
}

func TestBotToolSearchProductsKeepsToTheBotKnowledgeScope(t *testing.T) {
	tools, decisions, _ := newToolFixture()
	decisions[toolRun].BotAgentID = "bot-agent"
	playbooks := &stubPlaybookContent{content: &types.PlaybookContent{KnowledgeTags: []string{"Giày"}}}
	tools.UsePlaybooks(playbooks)
	ctx := context.Background()
	// "Áo thun basic" is in category Áo, outside the scope; the uncategorized sneaker is shared.
	result, err := tools.Execute(ctx, toolTenant, toolRun, BotToolSearchProducts, `{"query":"ao thun"}`)
	if err != nil || len(result.Records) != 0 {
		t.Fatalf("out-of-scope product returned: %+v %v", result, err)
	}
	result, err = tools.Execute(ctx, toolTenant, toolRun, BotToolSearchProducts, `{"query":"giay sneaker"}`)
	if err != nil || len(result.Records) != 1 || result.Records[0].ID != "tool:product:p2" {
		t.Fatalf("uncategorized products stay shared: %+v %v", result, err)
	}
	// Tag keys ignore case and spacing.
	playbooks.content = &types.PlaybookContent{KnowledgeTags: []string{"  áo "}}
	result, err = tools.Execute(ctx, toolTenant, toolRun, BotToolSearchProducts, `{"query":"ao thun"}`)
	if err != nil || len(result.Records) != 1 || result.Records[0].ID != "tool:product:p1" {
		t.Fatalf("in-scope product: %+v %v", result, err)
	}
}

func TestPlaybookKnowledgeTagsValidationAndRequest(t *testing.T) {
	content := types.PlaybookContent{SchemaVersion: 1, KnowledgeTags: []string{" Áo  Khoác ", "áo khoác", "", "Giày"}}
	out, problem := content.Normalize()
	if problem != nil || len(out.KnowledgeTags) != 2 || out.KnowledgeTags[0] != "Áo Khoác" || out.KnowledgeTags[1] != "Giày" {
		t.Fatalf("normalized: %q %v", out.KnowledgeTags, problem)
	}
	if keys := out.KnowledgeTagKeys(); len(keys) != 2 || keys[0] != "áo khoác" || keys[1] != "giày" {
		t.Fatalf("keys: %q", keys)
	}
	if empty, problem := (types.PlaybookContent{SchemaVersion: 1}).Normalize(); problem != nil || empty.KnowledgeTags == nil || len(empty.KnowledgeTags) != 0 {
		t.Fatalf("no tags: %q %v", empty.KnowledgeTags, problem)
	}
	many := make([]string, types.PlaybookKnowledgeTagsMax+1)
	for i := range many {
		many[i] = fmt.Sprintf("tag %d", i)
	}
	if _, problem := (types.PlaybookContent{SchemaVersion: 1, KnowledgeTags: many}).Normalize(); problem == nil || problem.Field != "knowledge_tags" {
		t.Fatalf("too many tags: %v", problem)
	}
	if _, problem := (types.PlaybookContent{SchemaVersion: 1, KnowledgeTags: []string{strings.Repeat("a", types.KnowledgeTagMaxLength+1)}}).Normalize(); problem == nil {
		t.Fatal("a tag over the length limit is rejected")
	}
	router := NewReplyRouterService(noHistory{}, nil, stubInstructions{}, &fakeAI{})
	request, err := router.aiRequest(context.Background(), types.ReplyProposal{TenantID: "t", TurnID: "u"}, types.MessagingMessage{ID: "m", Body: "hi"}, nil, replyStyle{playbook: &out})
	if err != nil || len(request.KnowledgeTags) != 2 || request.KnowledgeTags[0] != "áo khoác" {
		t.Fatalf("request: %q %v", request.KnowledgeTags, err)
	}
	request, err = router.aiRequest(context.Background(), types.ReplyProposal{TenantID: "t", TurnID: "u"}, types.MessagingMessage{ID: "m", Body: "hi"}, nil, replyStyle{})
	if err != nil || len(request.KnowledgeTags) != 0 {
		t.Fatalf("a bot without a playbook sees all knowledge: %q %v", request.KnowledgeTags, err)
	}
}

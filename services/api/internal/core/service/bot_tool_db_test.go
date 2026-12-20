package service

import (
	"context"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// The tools against the real sales repository on an Atlas-migrated PostgreSQL database: search, stock and order
// lookups stay inside the run's tenant.
func TestBotToolsAgainstSalesRepositoryPostgres(t *testing.T) {
	f := salesTestFixture(t)
	joinDefaultTeam(t, f)
	ctx := context.Background()
	price := decimal.NewFromInt(150000)
	mine, err := f.service.SaveProduct(ctx, f.tenant, f.sale, "", types.ProductInput{Name: "Áo thun basic", Category: "Áo", SKU: "AT-" + uuid.NewString()[:8], VariantName: "Size M", Price: &price})
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := f.service.SaveProduct(ctx, f.other, f.owner, "", types.ProductInput{Name: "Áo thun khác", SKU: "OT-" + uuid.NewString()[:8], VariantName: "M", Price: &price})
	if err != nil {
		t.Fatal(err)
	}
	variant := mine.Variants[0]
	if err := f.db.Create(&model.InventoryItem{ID: uuid.NewString(), TenantID: f.tenant, VariantID: variant.ID, OnHandQty: 9, ReservedQty: 2, AvailableQty: 7}).Error; err != nil {
		t.Fatal(err)
	}
	// Two customers' conversations in the tenant, each with an order created from one of its sessions.
	conversation := func(tenant string) (thread, turn string) {
		thread, turn = uuid.NewString(), uuid.NewString()
		if err := f.db.Exec(`INSERT INTO messaging_threads (id, tenant_id, external_key, display_name, created_at, updated_at, agent_id, state)
			VALUES (?, ?, ?, 'Khách', now(), now(), (SELECT id FROM agents WHERE tenant_id = ? AND is_default), 'bot')`, thread, tenant, uuid.NewString(), tenant).Error; err != nil {
			t.Fatal(err)
		}
		if err := f.db.Exec(`INSERT INTO messaging_turns (id, tenant_id, thread_id, lifecycle, handler_kind, context_revision, version, last_activity_at, first_seq, opened_at) VALUES (?, ?, ?, 'open', 'bot', 1, 1, now(), 1, now())`, turn, tenant, thread).Error; err != nil {
			t.Fatal(err)
		}
		return thread, turn
	}
	placeOrder := func(tenant, turn, thread string, total int64) model.Order {
		order := model.Order{ID: uuid.NewString(), TenantID: tenant, OrderNumber: "DH-" + uuid.NewString()[:6], Status: model.OrderStatusConfirmed,
			PaymentStatus: model.PaymentStatusPaid, TotalAmount: decimal.NewFromInt(total), Source: model.OrderSourceWebForm, DeliveryAddress: "12 Lê Lợi", MessagingTurnID: &turn, MessagingThreadID: &thread}
		if err := f.db.Create(&order).Error; err != nil {
			t.Fatal(err)
		}
		return order
	}
	thread, turn := conversation(f.tenant)
	otherThread, otherTurn := conversation(f.tenant)
	order := placeOrder(f.tenant, turn, thread, 300000)
	otherCustomer := placeOrder(f.tenant, otherTurn, otherThread, 900000)
	run := uuid.NewString()
	tools := NewBotToolService(toolDecisions{run: {ID: run, TenantID: f.tenant, ThreadID: thread, Mode: types.BotDecisionAct, Status: types.BotDecisionWaiting}}, repository.NewSalesRepository(f.db))

	found, appErr := tools.Execute(ctx, f.tenant, run, BotToolSearchProducts, `{"query":"ao thun"}`)
	if appErr != nil || len(found.Records) != 1 || found.Records[0].ID != "tool:product:"+mine.ID {
		t.Fatalf("search = %+v, %v", found, appErr)
	}
	if attrs := found.Records[0].Attributes; attrs["price"] != "150000" || attrs["stock"] != "7" || attrs["sku"] != variant.SKU {
		t.Fatalf("attributes = %v", attrs)
	}
	stock, appErr := tools.Execute(ctx, f.tenant, run, BotToolGetStock, `{"sku":"`+variant.SKU+`"}`)
	if appErr != nil || len(stock.Records) != 1 || stock.Records[0].Attributes["stock"] != "7" {
		t.Fatalf("stock = %+v, %v", stock, appErr)
	}
	other, appErr := tools.Execute(ctx, f.tenant, run, BotToolGetStock, `{"sku":"`+theirs.Variants[0].SKU+`"}`)
	if appErr != nil || len(other.Records) != 0 {
		t.Fatalf("other tenant's SKU = %+v, %v", other, appErr)
	}
	status, appErr := tools.Execute(ctx, f.tenant, run, BotToolOrderStatus, `{}`)
	if appErr != nil || len(status.Records) != 1 || status.Records[0].ID != "tool:order:"+order.ID ||
		status.Records[0].Attributes["payment_status"] != "paid" || status.Records[0].Attributes["total"] != "300000" {
		t.Fatalf("conversation orders = %+v, %v", status, appErr)
	}
	// Another customer's order number in the same tenant is not visible from this conversation.
	hidden, appErr := tools.Execute(ctx, f.tenant, run, BotToolOrderStatus, `{"order_number":"`+otherCustomer.OrderNumber+`"}`)
	if appErr != nil || len(hidden.Records) != 0 {
		t.Fatalf("other customer's order = %+v, %v", hidden, appErr)
	}
	if _, appErr := tools.Execute(ctx, f.other, run, BotToolOrderStatus, `{"order_number":"`+order.OrderNumber+`"}`); appErr == nil {
		t.Fatal("a run of one tenant read another tenant's data")
	}
}

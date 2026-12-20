package service

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"testing"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/order"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type salesFixture struct {
	db                               *gorm.DB
	service                          *SalesService
	tenant, other, owner, sale, peer string
}

func salesTestFixture(t *testing.T) salesFixture {
	t.Helper()
	db := testutil.Database(t)
	f := salesFixture{db: db, service: NewSalesService(repository.NewSalesRepository(db)), tenant: uuid.NewString(), other: uuid.NewString(), owner: "owner", sale: "sale", peer: "peer"}
	for _, id := range []string{f.tenant, f.other} {
		if err := db.Create(&model.Tenant{ID: id, Name: id, Slug: id, OwnerID: f.owner, Status: model.TenantStatusActive}).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.TenantMember{TenantID: id, UserID: f.owner, Role: model.RoleOwner}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, user := range []string{f.sale, f.peer} {
		if err := db.Create(&model.TenantMember{TenantID: f.tenant, UserID: user, Role: model.RoleMember}).Error; err != nil {
			t.Fatal(err)
		}
	}
	return f
}
func (f salesFixture) outboxEvents(t *testing.T, orderID string) []model.DomainEvent {
	t.Helper()
	var events []model.DomainEvent
	if err := f.db.Table("core_outbox").Where("aggregate_id = ? AND event_type = ?", orderID, model.DomainEventOrderConfirmed).Find(&events).Error; err != nil {
		t.Fatal(err)
	}
	return events
}

func requireSalesStatus(t *testing.T, err *apperrors.Error, status int) {
	t.Helper()
	if err == nil || err.GetHttpStatus() != status {
		t.Fatalf("expected status %d, got %v", status, err)
	}
}
func (f salesFixture) completeInput(t *testing.T) types.DraftInput {
	t.Helper()
	ctx := context.Background()
	customer, err := f.service.SaveCustomer(ctx, f.tenant, f.sale, "", types.CustomerInput{FullName: "Customer", Email: "customer@example.test"})
	if err != nil {
		t.Fatal(err)
	}
	product, err := f.service.SaveProduct(ctx, f.tenant, f.sale, "", types.ProductInput{Name: "Product", SKU: uuid.NewString(), VariantName: "Unit"})
	if err != nil {
		t.Fatal(err)
	}
	zero := decimal.Zero
	return types.DraftInput{CustomerID: &customer.ID, EmployeeID: &f.sale, Items: []types.DraftItemInput{{VariantID: product.Variants[0].ID, Quantity: 1, UnitPrice: &zero}}}
}
func TestSalesIncompleteDraftAndConfirmation(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	draft, err := f.service.SaveDraft(ctx, f.tenant, f.sale, "", types.DraftInput{})
	if err != nil {
		t.Fatal(err)
	}
	if draft.Status != model.OrderStatusDraft || draft.Version != 1 || len(draft.Items) != 0 {
		t.Fatalf("unexpected draft: %+v", draft)
	}
	_, err = f.service.Confirm(ctx, f.tenant, f.sale, draft.ID, 1)
	requireSalesStatus(t, err, 403)
	input := f.completeInput(t)
	input.Version = 1
	input.Items[0].UnitPrice = nil
	draft, err = f.service.SaveDraft(ctx, f.tenant, f.sale, draft.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.service.Confirm(ctx, f.tenant, f.sale, draft.ID, draft.Version)
	requireSalesStatus(t, err, 400)
	zero := decimal.Zero
	input.Items[0].UnitPrice = &zero
	input.Version = draft.Version
	input.RequiresDelivery = true
	draft, err = f.service.SaveDraft(ctx, f.tenant, f.sale, draft.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.service.Confirm(ctx, f.tenant, f.sale, draft.ID, draft.Version)
	requireSalesStatus(t, err, 400)
	input.Version = draft.Version
	input.DeliveryAddress = "Delivery address"
	draft, err = f.service.SaveDraft(ctx, f.tenant, f.sale, draft.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	confirmed, err := f.service.Confirm(ctx, f.tenant, f.sale, draft.ID, draft.Version)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Status != model.OrderStatusConfirmed || !confirmed.TotalAmount.IsZero() {
		t.Fatal("explicit zero must be confirmable")
	}
	// The returned order and its audit carry the persisted post-confirmation timestamp, not the draft's.
	var stored model.Order
	if err := f.db.Where("tenant_id = ? AND id = ?", f.tenant, draft.ID).First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if !confirmed.UpdatedAt.Equal(stored.UpdatedAt) || !confirmed.UpdatedAt.After(draft.UpdatedAt) {
		t.Fatalf("confirm returned updated_at %v, stored %v (draft %v)", confirmed.UpdatedAt, stored.UpdatedAt, draft.UpdatedAt)
	}
	var audit model.AuditLog
	if err := f.db.Where("action = ? AND entity_id = ?", "order.confirmed", draft.ID).First(&audit).Error; err != nil {
		t.Fatal(err)
	}
	var audited model.Order
	if err := json.Unmarshal([]byte(audit.AfterState), &audited); err != nil || !audited.UpdatedAt.Equal(stored.UpdatedAt) {
		t.Fatalf("confirmation audit carries a stale updated_at %v, stored %v", audited.UpdatedAt, stored.UpdatedAt)
	}
	_, err = f.service.Confirm(ctx, f.tenant, f.sale, draft.ID, draft.Version)
	requireSalesStatus(t, err, 409)
	// Only the committed confirmation leaves an outbox event; rejected attempts roll theirs back.
	events := f.outboxEvents(t, draft.ID)
	if len(events) != 1 || events[0].TenantID != f.tenant || events[0].EventType != model.DomainEventOrderConfirmed || events[0].State != model.DomainEventStatePending {
		t.Fatalf("expected one pending order.confirmed event, got %+v", events)
	}
	var payload order.OrderConfirmed
	if json.Unmarshal([]byte(events[0].Payload), &payload) != nil || payload.OrderID != draft.ID || payload.Version != confirmed.Version || payload.ConfirmedBy != f.sale || payload.OrderNumber != confirmed.OrderNumber || payload.Validate() != nil || payload.TotalAmount != confirmed.TotalAmount.String() {
		t.Fatalf("unexpected order.confirmed payload %s", events[0].Payload)
	}
	input.Version = confirmed.Version
	_, err = f.service.SaveDraft(ctx, f.tenant, f.sale, draft.ID, input)
	requireSalesStatus(t, err, 409)
	var count int64
	f.db.Model(&model.AuditLog{}).Where("action = ? AND entity_id = ?", "order.confirmed", draft.ID).Count(&count)
	if count != 1 {
		t.Fatalf("expected one confirmation audit, got %d", count)
	}
}
func TestSalesOrderListFilters(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	open, err := f.service.SaveDraft(ctx, f.tenant, f.owner, "", types.DraftInput{})
	if err != nil {
		t.Fatal(err)
	}
	input := f.completeInput(t)
	input.EmployeeID = &f.sale
	mine, err := f.service.SaveDraft(ctx, f.tenant, f.sale, "", input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Confirm(ctx, f.tenant, f.sale, mine.ID, mine.Version); err != nil {
		t.Fatal(err)
	}
	list := func(actor string, filter types.OrderListFilter) []model.Order {
		t.Helper()
		rows, total, err := f.service.Orders(ctx, f.tenant, actor, filter, 1, 20)
		if err != nil || int(total) != len(rows) {
			t.Fatal("order list failed", err)
		}
		return rows
	}
	has := func(rows []model.Order, id string) bool {
		for _, row := range rows {
			if row.ID == id {
				return true
			}
		}
		return false
	}
	for _, row := range list(f.sale, types.OrderListFilter{Assignee: "me"}) {
		if row.EmployeeID == nil || *row.EmployeeID != f.sale {
			t.Fatal("assignee=me returned another employee's order")
		}
	}
	if !has(list(f.sale, types.OrderListFilter{Assignee: "me", Status: "confirmed"}), mine.ID) {
		t.Fatal("confirmed own order missing")
	}
	if len(list(f.peer, types.OrderListFilter{Assignee: "me"})) != 0 {
		t.Fatal("assignee=me leaked orders to another member")
	}
	for _, row := range list(f.sale, types.OrderListFilter{Assignee: "unassigned"}) {
		if row.EmployeeID != nil {
			t.Fatal("assignee=unassigned returned an assigned order")
		}
	}
	drafts := list(f.sale, types.OrderListFilter{Status: "draft"})
	if has(drafts, mine.ID) || !has(drafts, open.ID) {
		t.Fatal("status=draft filter failed")
	}
	_, _, err = f.service.Orders(ctx, f.tenant, f.sale, types.OrderListFilter{Status: "paid"}, 1, 20)
	requireSalesStatus(t, err, 400)
	_, _, err = f.service.Orders(ctx, f.tenant, f.sale, types.OrderListFilter{Assignee: "everyone"}, 1, 20)
	requireSalesStatus(t, err, 400)
	_, _, err = f.service.Orders(ctx, f.other, f.sale, types.OrderListFilter{Assignee: "me"}, 1, 20)
	requireSalesStatus(t, err, 403)
}
func TestSalesTenantAndAssignmentBoundaries(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	input := f.completeInput(t)
	_, _, err := f.service.Customers(ctx, f.other, f.sale, 1, 20)
	requireSalesStatus(t, err, 403)
	_, err = f.service.SaveDraft(ctx, f.other, f.owner, "", input)
	requireSalesStatus(t, err, 404)
	foreign := input
	foreign.CustomerID = nil
	foreign.EmployeeID = nil
	_, err = f.service.SaveDraft(ctx, f.other, f.owner, "", foreign)
	requireSalesStatus(t, err, 404)
	input.EmployeeID = &f.peer
	_, err = f.service.SaveDraft(ctx, f.tenant, f.sale, "", input)
	requireSalesStatus(t, err, 403)
	input.EmployeeID = &f.sale
	draft, err := f.service.SaveDraft(ctx, f.tenant, f.sale, "", input)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.service.Confirm(ctx, f.tenant, f.owner, draft.ID, draft.Version)
	requireSalesStatus(t, err, 403)
	input.Version = draft.Version
	_, err = f.service.SaveDraft(ctx, f.tenant, f.peer, draft.ID, input)
	requireSalesStatus(t, err, 403)
	input.EmployeeID = &f.peer
	draft, err = f.service.SaveDraft(ctx, f.tenant, f.owner, draft.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.service.Confirm(ctx, f.tenant, f.sale, draft.ID, draft.Version)
	requireSalesStatus(t, err, 403)
	if _, err = f.service.Confirm(ctx, f.tenant, f.peer, draft.ID, draft.Version); err != nil {
		t.Fatal(err)
	}
}
func TestSalesValidationRollbackAndStaleEdit(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	input := f.completeInput(t)
	draft, err := f.service.SaveDraft(ctx, f.tenant, f.sale, "", input)
	if err != nil {
		t.Fatal(err)
	}
	bad := input
	bad.Version = draft.Version
	bad.Notes = "must roll back"
	bad.Items = []types.DraftItemInput{{VariantID: "missing", Quantity: 1}}
	_, err = f.service.SaveDraft(ctx, f.tenant, f.sale, draft.ID, bad)
	requireSalesStatus(t, err, 404)
	stored, err := f.service.Order(ctx, f.tenant, f.sale, draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Version != 1 || stored.Notes != "" || len(stored.Items) != 1 {
		t.Fatal("failed command modified the draft")
	}
	input.Version = 1
	input.Notes = "latest"
	_, err = f.service.SaveDraft(ctx, f.tenant, f.sale, draft.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.service.SaveDraft(ctx, f.tenant, f.sale, draft.ID, input)
	requireSalesStatus(t, err, 409)
	negative := decimal.NewFromInt(-1)
	bad.Items = []types.DraftItemInput{{VariantID: input.Items[0].VariantID, Quantity: 1, UnitPrice: &negative}}
	bad.Version = 2
	_, err = f.service.SaveDraft(ctx, f.tenant, f.sale, draft.ID, bad)
	requireSalesStatus(t, err, 400)
}
func TestSalesCatalogMissingContactsAndPrices(t *testing.T) {
	f := salesTestFixture(t)
	ctx := context.Background()
	for _, name := range []string{"One", "Two"} {
		if _, err := f.service.SaveCustomer(ctx, f.tenant, f.sale, "", types.CustomerInput{FullName: name}); err != nil {
			t.Fatal(err)
		}
	}
	input := f.completeInput(t)
	draft, err := f.service.SaveDraft(ctx, f.tenant, f.sale, "", input)
	if err != nil {
		t.Fatal(err)
	}
	customer, err := f.service.SaveCustomer(ctx, f.tenant, f.sale, *input.CustomerID, types.CustomerInput{FullName: "No contact"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.service.Confirm(ctx, f.tenant, f.sale, draft.ID, draft.Version)
	requireSalesStatus(t, err, 400)
	if customer.Email != "" {
		t.Fatal("clearing optional fields must persist")
	}
	rows, _, err := f.service.Products(ctx, f.tenant, f.sale, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Variants[0].PriceProvided {
		t.Fatal("missing catalog price became zero")
	}
	if err := f.service.ArchiveProduct(ctx, f.tenant, f.sale, rows[0].ID); err != nil {
		t.Fatal(err)
	}
	_, err = f.service.SaveDraft(ctx, f.tenant, f.sale, "", input)
	requireSalesStatus(t, err, 404)
}
func TestSalesConcurrentConfirmationPostgres(t *testing.T) {
	if os.Getenv("SALES_TEST_DATABASE_URL") == "" && os.Getenv("API_TEST_DATABASE_URL") == "" {
		t.Skip("set SALES_TEST_DATABASE_URL to a disposable PostgreSQL database for row-lock concurrency verification")
	}
	f := salesTestFixture(t)
	ctx := context.Background()
	input := f.completeInput(t)
	draft, err := f.service.SaveDraft(ctx, f.tenant, f.sale, "", input)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan *apperrors.Error, 2)
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := f.service.Confirm(ctx, f.tenant, f.sale, draft.ID, draft.Version)
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	success, conflict := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if err.GetHttpStatus() == 409 {
			conflict++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("expected one winner and one conflict: %d/%d", success, conflict)
	}
	if events := f.outboxEvents(t, draft.ID); len(events) != 1 {
		t.Fatalf("expected exactly one order.confirmed event, got %d", len(events))
	}
}

func TestSalesConcurrentEditAndConfirmationPostgres(t *testing.T) {
	if os.Getenv("SALES_TEST_DATABASE_URL") == "" && os.Getenv("API_TEST_DATABASE_URL") == "" {
		t.Skip("requires disposable PostgreSQL row locks")
	}
	f := salesTestFixture(t)
	ctx := context.Background()
	input := f.completeInput(t)
	draft, err := f.service.SaveDraft(ctx, f.tenant, f.sale, "", input)
	if err != nil {
		t.Fatal(err)
	}
	input.Version = draft.Version
	input.Notes = "Concurrent edit"
	start := make(chan struct{})
	results := make(chan *apperrors.Error, 2)
	go func() { <-start; _, err := f.service.SaveDraft(ctx, f.tenant, f.sale, draft.ID, input); results <- err }()
	go func() {
		<-start
		_, err := f.service.Confirm(ctx, f.tenant, f.sale, draft.ID, draft.Version)
		results <- err
	}()
	close(start)
	winners, conflicts := 0, 0
	for i := 0; i < 2; i++ {
		err := <-results
		if err == nil {
			winners++
		} else if err.GetHttpStatus() == 409 {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if winners != 1 || conflicts != 1 {
		t.Fatalf("expected one edit/confirm winner, got %d winners and %d conflicts", winners, conflicts)
	}
	stored, err := f.service.Order(ctx, f.tenant, f.sale, draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Version != 2 {
		t.Fatalf("state changed more than once: version %d", stored.Version)
	}
}

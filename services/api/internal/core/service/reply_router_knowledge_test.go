package service

import (
	"context"
	"reflect"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

func TestRouterKnowledgeAnswerStaysPendingWithCitations(t *testing.T) {
	b := newBotFixture(t, setupBotReview)
	ctx := context.Background()
	product, err := b.service.SaveProduct(ctx, b.tenant, b.owner, "", types.ProductInput{Name: "Áo thun basic", SKU: "AO-1", VariantName: "M"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := NewKnowledgeService(repository.NewKnowledgeRepository(b.db)).Create(ctx, b.tenant, b.owner, types.KnowledgeDocumentInput{Title: "Đổi trả", Body: "7 ngày"})
	if err != nil {
		t.Fatal(err)
	}
	order := model.Order{ID: uuid.NewString(), TenantID: b.tenant, OrderNumber: "DH-77", Status: model.OrderStatusConfirmed, Source: model.OrderSourceWebForm}
	if err := b.db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}
	cited := []string{"product:" + product.ID, "document:" + doc.ID, "fact:f1", "product:" + product.ID, "order:x", "script:bad id", "document:" + uuid.NewString(),
		// Live tool records: products and orders are labelled from the tenant's own rows; other kinds are dropped.
		"tool:product:" + product.ID, "tool:order:" + order.ID, "tool:stock:" + product.ID, "tool:product:bad id", "tool:document:" + doc.ID}
	b.ai.run = types.AIRun{Route: "generate", CandidateKind: "generated", RequiresReview: true, Text: "Dạ áo thun basic còn hàng ạ", CitedSourceIDs: cited}
	message := b.customer(t, "c1", "áo thun còn không")
	b.route(t)
	if len(b.ai.started) != 1 || !b.ai.started[0].AllowKnowledgeAnswer {
		t.Fatalf("the router must opt into knowledge answers: %+v", b.ai.started)
	}
	detail := b.detail(t, message.ThreadID)
	if len(outbound(detail)) != 0 || !detail.Conversation.Turn.ReviewPending {
		t.Fatal("a knowledge answer waits for staff in suggest mode")
	}
	rows := b.proposals(t, detail.Conversation.Turn.ID)
	if rows[0].Status != types.ProposalPending || deref(rows[0].Route) != types.RouteAnswer || deref(rows[0].Source) != types.SourceAI {
		t.Fatalf("unexpected proposal %+v", rows[0])
	}
	if len(detail.Proposals) != 1 {
		t.Fatalf("expected the live proposal on the Desk: %+v", detail.Proposals)
	}
	want := []types.ProposalCitation{
		{SourceID: "product:" + product.ID, Kind: "product", Label: "Áo thun basic"},
		{SourceID: "document:" + doc.ID, Kind: "document", Label: "Đổi trả"},
		{SourceID: "fact:f1", Kind: "fact"},
		{SourceID: cited[6], Kind: "document"},
		{SourceID: "tool:product:" + product.ID, Kind: "product", Label: "Áo thun basic"},
		{SourceID: "tool:order:" + order.ID, Kind: "order", Label: "DH-77"},
	}
	if got := detail.Proposals[0].Citations; !reflect.DeepEqual(got, want) {
		t.Fatalf("citations must be validated, deduplicated and labelled:\n got %+v\nwant %+v", got, want)
	}
}

func TestAutoSendSendsModelWrittenClarifications(t *testing.T) {
	cases := []struct {
		name string
		run  types.AIRun
	}{
		{"requires review", types.AIRun{Route: "clarify", Text: "Anh/chị hỏi mẫu nào ạ?", RequiresReview: true}},
		{"generated kind", types.AIRun{Route: "clarify", Text: "Anh/chị hỏi mẫu nào ạ?", CandidateKind: "generated"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newBotFixture(t, setupBotAuto)
			b.ai.run = tc.run
			message := b.customer(t, "c1", "alo")
			b.route(t)
			detail := b.detail(t, message.ThreadID)
			rows := b.proposals(t, detail.Conversation.Turn.ID)
			if len(outbound(detail)) != 1 || rows[0].Status != types.ProposalAutoSent || deref(rows[0].Route) != types.RouteClarify {
				t.Fatalf("a model-written clarification is sent in auto_send: %+v", rows[0])
			}
		})
	}
}

func TestRouterUsesOnlyKnownAIHandoffReasons(t *testing.T) {
	for reason, want := range map[string]string{
		"customer_requested_staff": "customer_requested_staff",
		"business_review":          "business_review",
		"bot_off":                  "insufficient_information",
		"":                         "insufficient_information",
	} {
		b := newBotFixture(t, setupBotReview)
		b.ai.run = types.AIRun{Route: "human", HandoffReason: reason, NeedsHuman: true, Reason: "jev_customer_requested_human"}
		message := b.customer(t, "c1", "cho gặp nhân viên")
		b.route(t)
		b.requireThread(t, "AI reason "+reason, message.ThreadID, types.ThreadWaiting, want)
		if turn := b.turnOf(t, message.ThreadID); turn.CloseCause != types.TurnCloseHandedOff || turn.HandoffReason != want {
			t.Fatalf("AI reason %q: want %q, got %+v", reason, want, turn)
		}
	}
}

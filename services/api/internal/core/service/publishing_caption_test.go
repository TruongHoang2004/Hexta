package service

import (
	"context"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
)

type fakeCaptions struct {
	calls int
	text  string
	err   error
}

func (f *fakeCaptions) Caption(context.Context, types.CaptionRequest) (types.Caption, error) {
	f.calls++
	return types.Caption{Text: f.text}, f.err
}

func TestPublishingCaption(t *testing.T) {
	d := newDispatchFixture(t)
	ctx := context.Background()
	ai := &fakeCaptions{text: "Sale!"}
	input := types.CaptionRequest{Brief: "sale"}
	_, err := d.posts.Caption(ctx, d.f.tenant, d.f.owner, input)
	requireSalesStatus(t, err, 503)
	d.posts.WithCaptions(ai)
	// Someone without a channel never reaches the model.
	_, err = d.posts.Caption(ctx, d.f.tenant, d.f.sale, input)
	requireSalesStatus(t, err, 403)
	_, err = d.posts.Caption(ctx, d.f.tenant, d.f.owner, types.CaptionRequest{Brief: "  "})
	requireSalesStatus(t, err, 400)
	if ai.calls != 0 {
		t.Fatal("model called", ai.calls)
	}
	if got, err := d.posts.Caption(ctx, d.f.tenant, d.f.owner, input); err != nil || got.Text != "Sale!" || ai.calls != 1 {
		t.Fatal(got, err)
	}
	ai.err = types.ErrAIUnavailable
	_, err = d.posts.Caption(ctx, d.f.tenant, d.f.owner, input)
	requireSalesStatus(t, err, 503)
	ai.err, ai.text = nil, strings.Repeat("a", types.CaptionMaxDraft+1)
	_, err = d.posts.Caption(ctx, d.f.tenant, d.f.owner, input)
	requireSalesStatus(t, err, 503)
}

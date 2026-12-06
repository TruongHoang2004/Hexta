package service

import (
	"context"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
)

type stubInstructions struct {
	text string
	err  *apperrors.Error
}

func (s stubInstructions) TenantInstructions(context.Context, string) (string, *apperrors.Error) {
	return s.text, s.err
}

// noHistory is a router store with an empty session history; any other call would panic.
type noHistory struct{ repository.ReplyRouterStore }

func (noHistory) RecentMessages(context.Context, string, string, string, int) ([]types.MessagingMessage, *apperrors.Error) {
	return nil, nil
}

func TestInstructionConstraints(t *testing.T) {
	long := strings.Repeat("a", replyAIConstraintRunes)
	for name, tc := range map[string]struct {
		text string
		want []string
	}{
		"empty":                   {"", nil},
		"blank lines only":        {" \n\t\n  ", nil},
		"invisible format only":   {"​‍\n", nil},
		"short lines are merged":  {"Xưng em\n\n- Chào: Dạ shop chào ạ\n\tCảm ơn", []string{"Xưng em\n\n- Chào: Dạ shop chào ạ\n\tCảm ơn"}},
		"merge stops at the cap":  {strings.Repeat("b", 600) + "\n" + strings.Repeat("c", 400) + "\nd", []string{strings.Repeat("b", 600), strings.Repeat("c", 400) + "\nd"}},
		"exact cap stays whole":   {strings.Repeat("e", 499) + "\n" + strings.Repeat("f", 500), []string{strings.Repeat("e", 499) + "\n" + strings.Repeat("f", 500)}},
		"long line is hard-split": {"x\n" + long + "ữữ\ny", []string{"x", long, "ữữ\ny"}},
		"chunks are trimmed":      {"  a  \n" + strings.Repeat("g", 999), []string{"a", strings.Repeat("g", 999)}},
	} {
		if got := instructionConstraints(tc.text); !slices.Equal(got, tc.want) {
			t.Fatalf("%s: got %q, want %q", name, got, tc.want)
		}
	}

	// A long paragraph is split at a space, never inside a word: rejoined with a space it is the saved text.
	paragraph := strings.TrimSpace(strings.Repeat("gọi khách là chị ", 120))
	split := instructionConstraints(paragraph)
	if len(split) < 2 || strings.Join(split, " ") != paragraph {
		t.Fatalf("paragraph split changed the text: %q", split)
	}
	// Joining with a space reproduces the text only if every cut fell on a space (a cut inside a word would add one).
	for _, chunk := range split {
		if utf8.RuneCountInString(chunk) > replyAIConstraintRunes {
			t.Fatalf("chunk over the cap: %d runes", utf8.RuneCountInString(chunk))
		}
	}

	// Many full lines are capped at the AI contract's constraint count; every chunk stays within its length.
	lines := make([]string, replyAIConstraintLimit+5)
	for i := range lines {
		lines[i] = strings.Repeat("ạ", 700)
	}
	got := instructionConstraints(strings.Join(lines, "\n"))
	if len(got) != replyAIConstraintLimit || got[0] != lines[0] {
		t.Fatalf("expected %d chunks, got %d", replyAIConstraintLimit, len(got))
	}
	for _, chunk := range got {
		if utf8.RuneCountInString(chunk) > replyAIConstraintRunes {
			t.Fatal("chunk exceeds the constraint length")
		}
	}
	// The longest accepted instructions always fit.
	if got := instructionConstraints(strings.Repeat("ữ", types.AIInstructionsMaxRunes)); len(got) != 2 {
		t.Fatalf("2000 characters are two constraints, got %d", len(got))
	}
}

func TestAIRequestCarriesTenantInstructions(t *testing.T) {
	ctx := context.Background()
	job := types.ReplyProposal{ID: "job", TenantID: "tenant", TurnID: "turn"}
	message := types.MessagingMessage{ID: "m1", Body: "giá bao nhiêu"}

	router := NewReplyRouterService(noHistory{}, nil, stubInstructions{text: "Xưng em\nGọi khách là anh/chị"}, &fakeAI{})
	request, err := router.aiRequest(ctx, job, message, nil, replyStyle{})
	if err != nil || !slices.Equal(request.Constraints, []string{"Xưng em\nGọi khách là anh/chị"}) {
		t.Fatalf("constraints: %q %v", request.Constraints, err)
	}
	router = NewReplyRouterService(noHistory{}, nil, stubInstructions{}, &fakeAI{})
	if request, err := router.aiRequest(ctx, job, message, nil, replyStyle{}); err != nil || request.Constraints != nil {
		t.Fatalf("no instructions, no constraints: %q %v", request.Constraints, err)
	}

	// A failed read fails the attempt: the run is never started without the instructions.
	ai := &fakeAI{}
	router = NewReplyRouterService(nil, nil, stubInstructions{err: apperrors.ErrSystemError(ctx, "read failed")}, ai)
	if _, err := router.aiRequest(ctx, job, message, nil, replyStyle{}); err == nil {
		t.Fatal("a failed instructions read must be returned")
	}
	if _, _, err := router.askAI(ctx, job, message, nil, replyStyle{}); err == nil || len(ai.started) != 0 {
		t.Fatalf("no run starts when the instructions cannot be read: %v %d", err, len(ai.started))
	}
}

func TestRouterSendsSavedInstructionsToAI(t *testing.T) {
	b := newBotFixture(t, types.ReplyModeSuggest)
	ctx := context.Background()
	if _, err := b.instructions.Update(ctx, b.tenant, b.owner, types.AIInstructionsUpdate{Instructions: "Xưng em, gọi khách là anh/chị\n\tLuôn cảm ơn khách"}); err != nil {
		t.Fatal(err)
	}
	b.ai.run = types.AIRun{Route: "clarify", Text: "Dạ anh/chị cần mẫu nào ạ?"}
	b.customer(t, "c1", "alo shop")
	b.route(t)
	if len(b.ai.started) != 1 || !slices.Equal(b.ai.started[0].Constraints, []string{"Xưng em, gọi khách là anh/chị\n\tLuôn cảm ơn khách"}) {
		t.Fatalf("the run carries the owner's instructions: %+v", b.ai.started)
	}
}

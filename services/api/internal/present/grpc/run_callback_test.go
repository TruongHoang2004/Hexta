package grpc

import (
	"context"
	"testing"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	aiv1 "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai/rpc"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type recordingWaker struct {
	calls [][2]string
	err   *apperrors.Error
}

func (w *recordingWaker) Wake(_ context.Context, tenant, run string) *apperrors.Error {
	w.calls = append(w.calls, [2]string{tenant, run})
	return w.err
}

func TestRunCallbackAuthAndValidation(t *testing.T) {
	const token = "internal-token-at-least-24-characters"
	waker := &recordingWaker{}
	server := NewRunCallbackServer(token, waker)
	tenant, run := uuid.NewString(), uuid.NewString()
	with := func(auth string) context.Context {
		if auth == "" {
			return context.Background()
		}
		return metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", auth))
	}
	call := func(ctx context.Context, tenant, run string) codes.Code {
		_, err := server.NotifyRunCompleted(ctx, &aiv1.NotifyRunCompletedRequest{TenantId: tenant, RunId: run, Status: aiv1.RunStatus_RUN_STATUS_SUCCEEDED})
		return status.Code(err)
	}
	for name, auth := range map[string]string{"none": "", "wrong": "Bearer nope", "scheme": "Basic " + token} {
		if code := call(with(auth), tenant, run); code != codes.Unauthenticated {
			t.Fatalf("%s: %v", name, code)
		}
	}
	if code := call(with("Bearer "+token), "x", run); code != codes.InvalidArgument {
		t.Fatalf("bad tenant: %v", code)
	}
	if code := call(with("Bearer "+token), tenant, "x"); code != codes.InvalidArgument {
		t.Fatalf("bad run: %v", code)
	}
	if len(waker.calls) != 0 {
		t.Fatal("nothing is woken before validation passes")
	}
	if code := call(with("Bearer "+token), tenant, run); code != codes.OK || len(waker.calls) != 1 || waker.calls[0] != [2]string{tenant, run} {
		t.Fatalf("valid callback: %v %v", code, waker.calls)
	}
	waker.err = apperrors.ErrSystemError(context.Background(), "db down")
	if code := call(with("Bearer "+token), tenant, run); code != codes.Unavailable {
		t.Fatalf("storage failure: %v", code)
	}
	if code := NewRunCallbackServer("", waker); code == nil {
		t.Fatal("constructor")
	}
	if _, err := NewRunCallbackServer("", waker).NotifyRunCompleted(with("Bearer "), &aiv1.NotifyRunCompletedRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatal("an unconfigured token never authenticates")
	}
}

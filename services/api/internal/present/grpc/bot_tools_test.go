package grpc

import (
	"context"
	"testing"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	aiv1 "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai/rpc"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type stubTools struct {
	calls  int
	result *service.BotToolResult
	err    *apperrors.Error
}

func (s *stubTools) Execute(context.Context, string, string, string, string) (*service.BotToolResult, *apperrors.Error) {
	s.calls++
	return s.result, s.err
}

func TestToolServerAuthValidationAndErrorMapping(t *testing.T) {
	const token = "internal-token-at-least-24-characters"
	tools := &stubTools{result: &service.BotToolResult{Truncated: true, Records: []service.BotToolRecord{
		{ID: "tool:product:p1", Title: "Áo", Text: "t", Attributes: map[string]string{"price": "150000"}}}}}
	server := NewToolServer(token, tools)
	authed := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
	request := &aiv1.ExecuteToolRequest{TenantId: uuid.NewString(), RunId: uuid.NewString(), Tool: "search_products", ArgumentsJson: `{"query":"ao"}`}

	for name, ctx := range map[string]context.Context{
		"none":  context.Background(),
		"wrong": metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer nope")),
	} {
		if _, err := server.ExecuteTool(ctx, request); status.Code(err) != codes.Unauthenticated {
			t.Fatalf("%s: %v", name, err)
		}
	}
	bad := &aiv1.ExecuteToolRequest{TenantId: "x", RunId: request.RunId}
	if _, err := server.ExecuteTool(authed, bad); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("bad tenant: %v", err)
	}
	if tools.calls != 0 {
		t.Fatal("unauthenticated or invalid calls reached the tools")
	}

	response, err := server.ExecuteTool(authed, request)
	if err != nil || !response.Truncated || len(response.Records) != 1 || response.Records[0].Attributes["price"] != "150000" {
		t.Fatalf("response = %v, %v", response, err)
	}

	ctx := context.Background()
	for want, failure := range map[codes.Code]*apperrors.Error{
		codes.InvalidArgument:  apperrors.ErrBadRequest(ctx),
		codes.PermissionDenied: apperrors.ErrForbidden(ctx),
		codes.Unavailable:      apperrors.ErrSystemError(ctx, "db down"),
	} {
		tools.err = failure
		_, err := server.ExecuteTool(authed, request)
		if status.Code(err) != want || status.Convert(err).Message() == "db down" {
			t.Fatalf("want %v, got %v", want, err)
		}
	}
}

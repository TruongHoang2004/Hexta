package grpc

import (
	"context"
	"net/http"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	aiv1 "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai/rpc"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// BotToolExecutor runs one authorized bot tool call.
type BotToolExecutor interface {
	Execute(ctx context.Context, tenant, runID, tool, arguments string) (*service.BotToolResult, *apperrors.Error)
}

// ToolServer serves the AI service's live read-only tool calls (plan 2026-12-04 ai-live-tools) with the same
// internal bearer token as the run callback. Errors carry fixed messages only: never arguments or data.
type ToolServer struct {
	aiv1.UnimplementedAIToolServiceServer
	auth  *RunCallbackServer
	tools BotToolExecutor
}

func NewToolServer(token string, tools BotToolExecutor) *ToolServer {
	return &ToolServer{auth: &RunCallbackServer{token: token}, tools: tools}
}

func (s *ToolServer) ExecuteTool(ctx context.Context, request *aiv1.ExecuteToolRequest) (*aiv1.ExecuteToolResponse, error) {
	if err := s.auth.authorize(ctx); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(request.GetTenantId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid tenant ID")
	}
	if _, err := uuid.Parse(request.GetRunId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid run ID")
	}
	result, failure := s.tools.Execute(ctx, request.GetTenantId(), request.GetRunId(), request.GetTool(), request.GetArgumentsJson())
	if failure != nil {
		switch failure.HTTPStatus {
		case http.StatusBadRequest:
			return nil, status.Error(codes.InvalidArgument, "invalid tool call")
		case http.StatusForbidden, http.StatusNotFound:
			return nil, status.Error(codes.PermissionDenied, "run not authorized")
		default:
			return nil, status.Error(codes.Unavailable, "tool unavailable")
		}
	}
	response := &aiv1.ExecuteToolResponse{Truncated: result.Truncated}
	for _, record := range result.Records {
		response.Records = append(response.Records, &aiv1.ToolRecord{Id: record.ID, Title: record.Title, Text: record.Text, Attributes: record.Attributes})
	}
	return response, nil
}

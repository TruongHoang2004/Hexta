// Package grpc serves the API's internal gRPC endpoints.
package grpc

import (
	"context"
	"crypto/subtle"
	"strings"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	aiv1 "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai/rpc"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// RunWaker makes the routing job of a finished AI run due now.
type RunWaker interface {
	Wake(ctx context.Context, tenant, runID string) *apperrors.Error
}

// RunCallbackServer receives the AI service's run completion callback (agent conversation migration P8b). The call
// is authenticated with the shared internal AI token (constant-time compare), carries identifiers only and only
// makes the run's routing job due; the router then reads the run with GetRun and rechecks everything.
type RunCallbackServer struct {
	aiv1.UnimplementedAIRunCallbackServiceServer
	token string
	waker RunWaker
}

func NewRunCallbackServer(token string, waker RunWaker) *RunCallbackServer {
	return &RunCallbackServer{token: token, waker: waker}
}

func (s *RunCallbackServer) authorize(ctx context.Context) error {
	md, _ := metadata.FromIncomingContext(ctx)
	values := md.Get("authorization")
	if len(values) != 1 || !strings.HasPrefix(values[0], "Bearer ") || s.token == "" ||
		subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(values[0], "Bearer ")), []byte(s.token)) != 1 {
		return status.Error(codes.Unauthenticated, "invalid token")
	}
	return nil
}

func (s *RunCallbackServer) NotifyRunCompleted(ctx context.Context, request *aiv1.NotifyRunCompletedRequest) (*aiv1.NotifyRunCompletedResponse, error) {
	if err := s.authorize(ctx); err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(request.GetTenantId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid tenant ID")
	}
	if _, err := uuid.Parse(request.GetRunId()); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid run ID")
	}
	if err := s.waker.Wake(ctx, request.GetTenantId(), request.GetRunId()); err != nil {
		// The AI service retries nothing; the router's fallback poll still decides the job.
		return nil, status.Error(codes.Unavailable, "callback not recorded")
	}
	return &aiv1.NotifyRunCompletedResponse{}, nil
}

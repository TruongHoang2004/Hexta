package grpc

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	messagingv1 "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/messaging/rpc"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// InboundApplier stores one validated inbound customer message (service.IngressService).
type InboundApplier interface {
	Consume(ctx context.Context, e messaging.MessageReceived) *apperrors.Error
}

// ResultApplier records one connector delivery result (service.DeliveryService).
type ResultApplier interface {
	ConsumeResult(ctx context.Context, e delivery.SendCompleted) *apperrors.Error
}

// Maintainer runs the conversation-table cascades of settings changes (service.TurnMaintenanceService).
type Maintainer interface {
	RealignTurns(ctx context.Context, tenant, inbox, connection string) (int, *apperrors.Error)
	CancelPendingIntents(ctx context.Context, tenant, connection, reason string) *apperrors.Error
}

// cancelReason is "connection_" plus a connection status, the only reason the public API sends.
var cancelReason = regexp.MustCompile(`^connection_[a-z_]{1,40}$`)

// MessagingWriteServer is the write boundary of the messaging command process: the only endpoint through which the
// ingress worker's Kafka consumers change conversation tables. The caller is authenticated with the shared internal
// token (constant-time compare). A malformed or invalid event is answered InvalidArgument (the caller quarantines it
// before calling, so this is a contract violation); any failure of the mutation is Unavailable, which the caller
// retries without committing the Kafka offset. Both mutations are idempotent, so a retry never duplicates a message.
type MessagingWriteServer struct {
	messagingv1.UnimplementedMessagingWriteServiceServer
	token       string
	inbound     InboundApplier
	results     ResultApplier
	maintenance Maintainer
}

func NewMessagingWriteServer(token string, inbound InboundApplier, results ResultApplier, maintenance Maintainer) *MessagingWriteServer {
	return &MessagingWriteServer{token: token, inbound: inbound, results: results, maintenance: maintenance}
}

func (s *MessagingWriteServer) authorize(ctx context.Context) error {
	md, _ := metadata.FromIncomingContext(ctx)
	values := md.Get("authorization")
	if len(values) != 1 || !strings.HasPrefix(values[0], "Bearer ") || s.token == "" ||
		subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(values[0], "Bearer ")), []byte(s.token)) != 1 {
		return status.Error(codes.Unauthenticated, "invalid token")
	}
	return nil
}

func (s *MessagingWriteServer) ApplyInbound(ctx context.Context, request *messagingv1.ApplyInboundRequest) (*messagingv1.ApplyInboundResponse, error) {
	if err := s.authorize(ctx); err != nil {
		return nil, err
	}
	var event messaging.MessageReceived
	if json.Unmarshal(request.GetEvent(), &event) != nil || event.Validate() != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid inbound event")
	}
	if err := s.inbound.Consume(ctx, event); err != nil {
		return nil, status.Error(codes.Unavailable, "inbound not applied")
	}
	return &messagingv1.ApplyInboundResponse{}, nil
}

func (s *MessagingWriteServer) ApplySendResult(ctx context.Context, request *messagingv1.ApplySendResultRequest) (*messagingv1.ApplySendResultResponse, error) {
	if err := s.authorize(ctx); err != nil {
		return nil, err
	}
	var event delivery.SendCompleted
	if json.Unmarshal(request.GetEvent(), &event) != nil || event.Validate() != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid send result")
	}
	if err := s.results.ConsumeResult(ctx, event); err != nil {
		return nil, status.Error(codes.Unavailable, "send result not applied")
	}
	return &messagingv1.ApplySendResultResponse{}, nil
}

func (s *MessagingWriteServer) CancelPendingIntents(ctx context.Context, request *messagingv1.CancelPendingIntentsRequest) (*messagingv1.CancelPendingIntentsResponse, error) {
	if err := s.authorize(ctx); err != nil {
		return nil, err
	}
	if !validUUIDs(request.GetTenantId(), request.GetConnectionId()) || !cancelReason.MatchString(request.GetReason()) {
		return nil, status.Error(codes.InvalidArgument, "invalid cancellation request")
	}
	if err := s.maintenance.CancelPendingIntents(ctx, request.GetTenantId(), request.GetConnectionId(), request.GetReason()); err != nil {
		return nil, status.Error(codes.Unavailable, "cancellation not applied")
	}
	return &messagingv1.CancelPendingIntentsResponse{}, nil
}

func (s *MessagingWriteServer) RealignTurns(ctx context.Context, request *messagingv1.RealignTurnsRequest) (*messagingv1.RealignTurnsResponse, error) {
	if err := s.authorize(ctx); err != nil {
		return nil, err
	}
	inbox, connection := request.GetInboxId(), request.GetConnectionId()
	// Exactly one scope, each a UUID when set.
	if (inbox == "") == (connection == "") || !validUUIDs(request.GetTenantId()) || (inbox != "" && !validUUIDs(inbox)) || (connection != "" && !validUUIDs(connection)) {
		return nil, status.Error(codes.InvalidArgument, "invalid realignment request")
	}
	realigned, err := s.maintenance.RealignTurns(ctx, request.GetTenantId(), inbox, connection)
	if err != nil {
		return nil, status.Error(codes.Unavailable, "realignment not applied")
	}
	return &messagingv1.RealignTurnsResponse{Realigned: int32(realigned)}, nil
}

func validUUIDs(values ...string) bool {
	for _, value := range values {
		if _, err := uuid.Parse(value); err != nil {
			return false
		}
	}
	return true
}

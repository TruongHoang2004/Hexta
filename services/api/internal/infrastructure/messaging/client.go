// Package messaging is the client of the messaging command process's write boundary
// (hexta.messaging.v1.MessagingWriteService). Processes other than the messaging command process never open write
// transactions on conversation tables; the ingress worker forwards each consumed Kafka event through this client.
package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	rpc "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/messaging/rpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

// callTimeout bounds one unary RPC. The consumer retries a failed call every second without committing the offset.
const callTimeout = 10 * time.Second

// ErrNotConfigured is returned by an unconfigured client, so a missing address stalls the consumer visibly instead of
// silently dropping events.
var ErrNotConfigured = errors.New("messaging write address not configured")

// Client calls the messaging command process with the shared internal token.
type Client struct {
	conn   *grpc.ClientConn
	client rpc.MessagingWriteServiceClient
	token  string
}

// NewClient builds a client for host:port addr. An empty addr yields an unconfigured client whose calls fail.
// Transport is plaintext gRPC on the private service network, like the AI run and media clients.
func NewClient(addr, token string) (*Client, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" || strings.Contains(addr, "${") {
		return &Client{}, nil
	}
	if len(token) < 24 || strings.ContainsAny(addr, "/@?#") {
		return nil, errors.New("invalid messaging write configuration")
	}
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, errors.New("invalid messaging write configuration")
	}
	return &Client{conn: conn, client: rpc.NewMessagingWriteServiceClient(conn), token: token}, nil
}

// Close releases the connection; safe on an unconfigured client.
func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

func (c *Client) call(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	return metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+c.token), cancel
}

// Consume forwards one validated inbound message; it satisfies the consumer's apply step.
func (c *Client) Consume(ctx context.Context, e messaging.MessageReceived) *apperrors.Error {
	if c.client == nil {
		return apperrors.ErrSystemError(ctx, ErrNotConfigured.Error())
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return apperrors.ErrSystemError(ctx, "encode inbound event")
	}
	ctx, cancel := c.call(ctx)
	defer cancel()
	if _, err := c.client.ApplyInbound(ctx, &rpc.ApplyInboundRequest{Event: payload}); err != nil {
		return apperrors.ErrSystemError(ctx, "messaging write unavailable")
	}
	return nil
}

// ConsumeResult forwards one connector delivery result.
func (c *Client) ConsumeResult(ctx context.Context, e delivery.SendCompleted) *apperrors.Error {
	if c.client == nil {
		return apperrors.ErrSystemError(ctx, ErrNotConfigured.Error())
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return apperrors.ErrSystemError(ctx, "encode send result")
	}
	ctx, cancel := c.call(ctx)
	defer cancel()
	if _, err := c.client.ApplySendResult(ctx, &rpc.ApplySendResultRequest{Event: payload}); err != nil {
		return apperrors.ErrSystemError(ctx, "messaging write unavailable")
	}
	return nil
}

// CancelPendingIntents asks the command process to fail the undelivered sends of a paused or disconnected connection.
func (c *Client) CancelPendingIntents(ctx context.Context, tenant, connection, reason string) *apperrors.Error {
	if c.client == nil {
		return apperrors.ErrSystemError(ctx, ErrNotConfigured.Error())
	}
	ctx, cancel := c.call(ctx)
	defer cancel()
	if _, err := c.client.CancelPendingIntents(ctx, &rpc.CancelPendingIntentsRequest{TenantId: tenant, ConnectionId: connection, Reason: reason}); err != nil {
		return apperrors.ErrSystemError(ctx, "messaging write unavailable")
	}
	return nil
}

// RealignTurns asks the command process to recompute the inbox and bot of one inbox's or one connection's turns.
func (c *Client) RealignTurns(ctx context.Context, tenant, inbox, connection string) (int, *apperrors.Error) {
	if c.client == nil {
		return 0, apperrors.ErrSystemError(ctx, ErrNotConfigured.Error())
	}
	ctx, cancel := c.call(ctx)
	defer cancel()
	response, err := c.client.RealignTurns(ctx, &rpc.RealignTurnsRequest{TenantId: tenant, InboxId: inbox, ConnectionId: connection})
	if err != nil {
		return 0, apperrors.ErrSystemError(ctx, "messaging write unavailable")
	}
	return int(response.GetRealigned()), nil
}

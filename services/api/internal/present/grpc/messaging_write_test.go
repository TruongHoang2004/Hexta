package grpc

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	messagingv1 "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/messaging/rpc"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type recordingWriter struct {
	inbound   []messaging.MessageReceived
	results   []delivery.SendCompleted
	cancelled [][3]string
	realigned [][3]string
	count     int
	err       *apperrors.Error
}

func (w *recordingWriter) CancelPendingIntents(_ context.Context, tenant, connection, reason string) *apperrors.Error {
	w.cancelled = append(w.cancelled, [3]string{tenant, connection, reason})
	return w.err
}

func (w *recordingWriter) RealignTurns(_ context.Context, tenant, inbox, connection string) (int, *apperrors.Error) {
	w.realigned = append(w.realigned, [3]string{tenant, inbox, connection})
	return w.count, w.err
}

func (w *recordingWriter) Consume(_ context.Context, e messaging.MessageReceived) *apperrors.Error {
	w.inbound = append(w.inbound, e)
	return w.err
}

func (w *recordingWriter) ConsumeResult(_ context.Context, e delivery.SendCompleted) *apperrors.Error {
	w.results = append(w.results, e)
	return w.err
}

func inboundEvent() messaging.MessageReceived {
	meta := events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: uuid.NewString(), OccurredAt: time.Now().UTC()}
	return messaging.MessageReceived{Meta: meta, Platform: "facebook", ConnectionID: uuid.NewString(), ConnectionVersion: 1, AccountID: "page", ConversationKey: "psid", MessageID: "m1", SourceIdentity: "message:m1", Sender: "psid", Recipient: "page", Direction: "inbound", SourceAt: time.Now().UTC(), Acquisition: "webhook", Purpose: "live", Text: "hello"}
}

func resultEvent() delivery.SendCompleted {
	meta := events.Meta{EventID: uuid.NewString(), CorrelationID: uuid.NewString(), TenantID: uuid.NewString(), OccurredAt: time.Now().UTC()}
	return delivery.SendCompleted{Meta: meta, IntentID: uuid.NewString(), AttemptID: uuid.NewString(), ConnectionID: uuid.NewString(), Status: delivery.StatusSent, ProviderMessageID: "p1"}
}

func TestMessagingWriteAuthValidationAndFailure(t *testing.T) {
	const token = "internal-token-at-least-24-characters"
	writer := &recordingWriter{}
	server := NewMessagingWriteServer(token, writer, writer, writer)
	with := func(auth string) context.Context {
		if auth == "" {
			return context.Background()
		}
		return metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", auth))
	}
	inbound := func(ctx context.Context, payload []byte) codes.Code {
		_, err := server.ApplyInbound(ctx, &messagingv1.ApplyInboundRequest{Event: payload})
		return status.Code(err)
	}
	result := func(ctx context.Context, payload []byte) codes.Code {
		_, err := server.ApplySendResult(ctx, &messagingv1.ApplySendResultRequest{Event: payload})
		return status.Code(err)
	}
	in, _ := json.Marshal(inboundEvent())
	out, _ := json.Marshal(resultEvent())

	for name, auth := range map[string]string{"none": "", "wrong": "Bearer nope", "scheme": "Basic " + token} {
		if code := inbound(with(auth), in); code != codes.Unauthenticated {
			t.Fatalf("inbound %s: %v", name, code)
		}
		if code := result(with(auth), out); code != codes.Unauthenticated {
			t.Fatalf("result %s: %v", name, code)
		}
	}
	good := with("Bearer " + token)
	// A payload that does not decode or validate never reaches the store.
	for name, payload := range map[string][]byte{"garbage": []byte("{"), "empty": []byte("{}")} {
		if code := inbound(good, payload); code != codes.InvalidArgument {
			t.Fatalf("inbound %s: %v", name, code)
		}
		if code := result(good, payload); code != codes.InvalidArgument {
			t.Fatalf("result %s: %v", name, code)
		}
	}
	if len(writer.inbound)+len(writer.results) != 0 {
		t.Fatal("nothing is applied before authentication and validation pass")
	}
	// The JSON the client sends survives the round trip and validates.
	if code := inbound(good, in); code != codes.OK || len(writer.inbound) != 1 {
		t.Fatalf("inbound: %v %d", code, len(writer.inbound))
	}
	if code := result(good, out); code != codes.OK || len(writer.results) != 1 {
		t.Fatalf("result: %v %d", code, len(writer.results))
	}
	// A failed mutation is retryable, so the consumer does not commit the offset.
	writer.err = apperrors.ErrSystemError(context.Background(), "db down")
	if code := inbound(good, in); code != codes.Unavailable {
		t.Fatalf("inbound storage failure: %v", code)
	}
	if code := result(good, out); code != codes.Unavailable {
		t.Fatalf("result storage failure: %v", code)
	}
}

func TestMessagingWriteCascades(t *testing.T) {
	const token = "internal-token-at-least-24-characters"
	writer := &recordingWriter{count: 3}
	server := NewMessagingWriteServer(token, writer, writer, writer)
	good := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
	tenant, connection, inbox := uuid.NewString(), uuid.NewString(), uuid.NewString()
	cancel := func(ctx context.Context, tenant, connection, reason string) codes.Code {
		_, err := server.CancelPendingIntents(ctx, &messagingv1.CancelPendingIntentsRequest{TenantId: tenant, ConnectionId: connection, Reason: reason})
		return status.Code(err)
	}
	realign := func(ctx context.Context, tenant, inbox, connection string) (int32, codes.Code) {
		response, err := server.RealignTurns(ctx, &messagingv1.RealignTurnsRequest{TenantId: tenant, InboxId: inbox, ConnectionId: connection})
		return response.GetRealigned(), status.Code(err)
	}
	if code := cancel(context.Background(), tenant, connection, "connection_paused"); code != codes.Unauthenticated {
		t.Fatalf("cancel without token: %v", code)
	}
	if _, code := realign(context.Background(), tenant, inbox, ""); code != codes.Unauthenticated {
		t.Fatalf("realign without token: %v", code)
	}
	for name, args := range map[string][3]string{
		"bad tenant": {"x", connection, "connection_paused"}, "bad connection": {tenant, "x", "connection_paused"},
		"free text reason": {tenant, connection, "anything; DROP"}, "no prefix": {tenant, connection, "paused"}, "empty reason": {tenant, connection, ""},
	} {
		if code := cancel(good, args[0], args[1], args[2]); code != codes.InvalidArgument {
			t.Fatalf("cancel %s: %v", name, code)
		}
	}
	for name, args := range map[string][3]string{
		"both scopes": {tenant, inbox, connection}, "no scope": {tenant, "", ""}, "bad tenant": {"x", inbox, ""}, "bad inbox": {tenant, "x", ""}, "bad connection": {tenant, "", "x"},
	} {
		if _, code := realign(good, args[0], args[1], args[2]); code != codes.InvalidArgument {
			t.Fatalf("realign %s: %v", name, code)
		}
	}
	if len(writer.cancelled)+len(writer.realigned) != 0 {
		t.Fatal("nothing runs before authentication and validation pass")
	}
	if code := cancel(good, tenant, connection, "connection_disconnected"); code != codes.OK || len(writer.cancelled) != 1 || writer.cancelled[0] != [3]string{tenant, connection, "connection_disconnected"} {
		t.Fatalf("cancel: %v %v", code, writer.cancelled)
	}
	if count, code := realign(good, tenant, inbox, ""); code != codes.OK || count != 3 || writer.realigned[0] != [3]string{tenant, inbox, ""} {
		t.Fatalf("realign inbox: %v %d %v", code, count, writer.realigned)
	}
	if _, code := realign(good, tenant, "", connection); code != codes.OK || writer.realigned[1] != [3]string{tenant, "", connection} {
		t.Fatalf("realign connection: %v %v", code, writer.realigned)
	}
	writer.err = apperrors.ErrSystemError(context.Background(), "db down")
	if code := cancel(good, tenant, connection, "connection_paused"); code != codes.Unavailable {
		t.Fatalf("cancel storage failure: %v", code)
	}
	if _, code := realign(good, tenant, inbox, ""); code != codes.Unavailable {
		t.Fatalf("realign storage failure: %v", code)
	}
}

package transport

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	mediav1 "github.com/TruongHoang2004/Hexta/packages/shared/gen/go/media/v1"
	"github.com/TruongHoang2004/Hexta/services/media/internal/fetch"
	"github.com/TruongHoang2004/Hexta/services/media/internal/service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const testToken = "test-media-internal-token"

// client starts a server whose service has no store: these tests only reach validation, which runs first.
func client(t *testing.T) mediav1.MediaServiceClient {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(testToken, &service.Media{Policy: fetch.DefaultPolicy(), RetentionDays: 180})
	go srv.Serve(lis)
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return mediav1.NewMediaServiceClient(conn)
}

func authed(token string) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+token)
}

func TestBearerTokenRequired(t *testing.T) {
	c := client(t)
	req := &mediav1.GetMediaRequest{TenantId: "t1", MediaIds: []string{"x"}}
	for _, ctx := range []context.Context{context.Background(), authed("wrong-token-wrong-token"), metadata.AppendToOutgoingContext(context.Background(), "authorization", testToken)} {
		if _, err := c.GetMedia(ctx, req); status.Code(err) != codes.Unauthenticated {
			t.Fatal("unauthenticated call accepted", err)
		}
	}
	// With the token the call reaches validation.
	if _, err := c.GetMedia(authed(testToken), req); status.Code(err) != codes.InvalidArgument {
		t.Fatal("authenticated call", err)
	}
}

func TestValidationCodes(t *testing.T) {
	c := client(t)
	ctx := authed(testToken)
	cases := []struct {
		name string
		call func() error
		code codes.Code
	}{
		{"ingest without kind", func() error {
			_, err := c.IngestRemote(ctx, &mediav1.IngestRemoteRequest{TenantId: "t1", IdempotencyKey: "k", Url: "https://api.telegram.org/file/x"})
			return err
		}, codes.InvalidArgument},
		{"ingest disallowed host", func() error {
			_, err := c.IngestRemote(ctx, &mediav1.IngestRemoteRequest{TenantId: "t1", Kind: mediav1.Kind_KIND_IMAGE, IdempotencyKey: "k", Url: "https://169.254.169.254/latest"})
			return err
		}, codes.InvalidArgument},
		{"ingest bad tenant", func() error {
			_, err := c.IngestRemote(ctx, &mediav1.IngestRemoteRequest{TenantId: "../t", Kind: mediav1.Kind_KIND_IMAGE, IdempotencyKey: "k", Url: "https://api.telegram.org/file/x"})
			return err
		}, codes.InvalidArgument},
		{"get too many ids", func() error {
			ids := make([]string, 101)
			for i := range ids {
				ids[i] = "00000000-0000-0000-0000-000000000001"
			}
			_, err := c.GetMedia(ctx, &mediav1.GetMediaRequest{TenantId: "t1", MediaIds: ids})
			return err
		}, codes.InvalidArgument},
		{"get unknown variant", func() error {
			_, err := c.GetMedia(ctx, &mediav1.GetMediaRequest{TenantId: "t1", MediaIds: []string{"00000000-0000-0000-0000-000000000001"}, Variants: []string{"huge"}})
			return err
		}, codes.InvalidArgument},
		{"upload over the limit", func() error {
			_, err := c.CreateUpload(ctx, &mediav1.CreateUploadRequest{TenantId: "t1", Kind: mediav1.Kind_KIND_IMAGE, IdempotencyKey: "k", SizeBytes: 10<<20 + 1})
			return err
		}, codes.ResourceExhausted},
		{"upload avatar", func() error {
			_, err := c.CreateUpload(ctx, &mediav1.CreateUploadRequest{TenantId: "t1", Kind: mediav1.Kind_KIND_AVATAR, IdempotencyKey: "k", SizeBytes: 10})
			return err
		}, codes.InvalidArgument},
		{"complete bad id", func() error {
			_, err := c.CompleteUpload(ctx, &mediav1.CompleteUploadRequest{TenantId: "t1", MediaId: "nope"})
			return err
		}, codes.InvalidArgument},
		{"delete without ids", func() error {
			_, err := c.DeleteMedia(ctx, &mediav1.DeleteMediaRequest{TenantId: "t1"})
			return err
		}, codes.InvalidArgument},
		{"delete tenant without tenant", func() error {
			_, err := c.DeleteTenant(ctx, &mediav1.DeleteTenantRequest{})
			return err
		}, codes.InvalidArgument},
	}
	for _, tc := range cases {
		if got := status.Code(tc.call()); got != tc.code {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.code)
		}
	}
}

func TestInternalErrorsHideDetail(t *testing.T) {
	err := toStatus(errors.New("pq: password authentication failed for user hexta_media at 10.0.0.5"))
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "internal error" {
		t.Fatal(err)
	}
	if status.Code(toStatus(&service.Error{Kind: service.ErrNotFound, Reason: "media not found"})) != codes.NotFound {
		t.Fatal("not found")
	}
	if status.Code(toStatus(&service.Error{Kind: service.ErrPrecondition, Reason: "x"})) != codes.FailedPrecondition {
		t.Fatal("precondition")
	}
}

func TestHealth(t *testing.T) {
	ok := httptest.NewRecorder()
	Health(func(context.Context) error { return nil }).ServeHTTP(ok, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	down := httptest.NewRecorder()
	Health(func(context.Context) error { return errors.New("down") }).ServeHTTP(down, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if ok.Code != http.StatusOK || down.Code != http.StatusServiceUnavailable {
		t.Fatal(ok.Code, down.Code)
	}
}

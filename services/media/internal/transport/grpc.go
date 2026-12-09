// Package transport exposes the media service over internal gRPC (bearer token) and an HTTP health endpoint.
package transport

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"time"

	mediav1 "github.com/TruongHoang2004/Hexta/packages/shared/gen/go/media/v1"
	"github.com/TruongHoang2004/Hexta/services/media/internal/model"
	"github.com/TruongHoang2004/Hexta/services/media/internal/service"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Auth rejects calls without "authorization: Bearer <token>" (MEDIA_INTERNAL_TOKEN), compared in constant time.
func Auth(token string) grpc.UnaryServerInterceptor {
	want := []byte("Bearer " + token)
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
		md, _ := metadata.FromIncomingContext(ctx)
		values := md.Get("authorization")
		if len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), want) != 1 {
			return nil, status.Error(codes.Unauthenticated, "unauthenticated")
		}
		return next(ctx, req)
	}
}

// NewServer returns a gRPC server with the auth interceptor and the media service registered.
func NewServer(token string, media *service.Media) *grpc.Server {
	s := grpc.NewServer(grpc.UnaryInterceptor(Auth(token)), grpc.MaxRecvMsgSize(1<<20))
	mediav1.RegisterMediaServiceServer(s, &Server{Media: media})
	return s
}

type Server struct {
	mediav1.UnimplementedMediaServiceServer
	Media *service.Media
}

func (s *Server) IngestRemote(ctx context.Context, r *mediav1.IngestRemoteRequest) (*mediav1.Media, error) {
	o, err := s.Media.IngestRemote(ctx, service.IngestInput{TenantID: r.GetTenantId(), Kind: kindFromProto(r.GetKind()), IdempotencyKey: r.GetIdempotencyKey(), URL: r.GetUrl(), FilenameHint: r.GetFilenameHint()})
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(service.View{Object: o}, time.Time{}), nil
}

func (s *Server) CreateUpload(ctx context.Context, r *mediav1.CreateUploadRequest) (*mediav1.Upload, error) {
	u, err := s.Media.CreateUpload(ctx, service.UploadInput{TenantID: r.GetTenantId(), Kind: kindFromProto(r.GetKind()), IdempotencyKey: r.GetIdempotencyKey(), Filename: r.GetFilename(), ContentType: r.GetContentType(), SizeBytes: r.GetSizeBytes()})
	if err != nil {
		return nil, toStatus(err)
	}
	return &mediav1.Upload{Media: toProto(service.View{Object: u.Object}, time.Time{}), PutUrl: u.PutURL, PutHeaders: u.Headers, ExpiresAt: timestamppb.New(u.ExpiresAt)}, nil
}

func (s *Server) CompleteUpload(ctx context.Context, r *mediav1.CompleteUploadRequest) (*mediav1.Media, error) {
	o, err := s.Media.CompleteUpload(ctx, r.GetTenantId(), r.GetMediaId())
	if err != nil {
		return nil, toStatus(err)
	}
	return toProto(service.View{Object: o}, time.Time{}), nil
}

func (s *Server) GetMedia(ctx context.Context, r *mediav1.GetMediaRequest) (*mediav1.GetMediaResponse, error) {
	views, expires, err := s.Media.Get(ctx, service.GetInput{TenantID: r.GetTenantId(), IDs: r.GetMediaIds(), Variants: r.GetVariants(), TTL: time.Duration(r.GetUrlTtlSeconds()) * time.Second})
	if err != nil {
		return nil, toStatus(err)
	}
	out := &mediav1.GetMediaResponse{Media: make([]*mediav1.Media, 0, len(views))}
	for _, v := range views {
		out.Media = append(out.Media, toProto(v, expires))
	}
	return out, nil
}

func (s *Server) DeleteMedia(ctx context.Context, r *mediav1.DeleteMediaRequest) (*mediav1.DeleteMediaResponse, error) {
	n, err := s.Media.Delete(ctx, r.GetTenantId(), r.GetMediaIds())
	if err != nil {
		return nil, toStatus(err)
	}
	return &mediav1.DeleteMediaResponse{Deleted: int32(n)}, nil
}

func (s *Server) DeleteTenant(ctx context.Context, r *mediav1.DeleteTenantRequest) (*mediav1.DeleteTenantResponse, error) {
	n, err := s.Media.DeleteTenant(ctx, r.GetTenantId())
	if err != nil {
		return nil, toStatus(err)
	}
	return &mediav1.DeleteTenantResponse{Deleted: int32(n)}, nil
}

func (s *Server) SetPinned(ctx context.Context, r *mediav1.SetPinnedRequest) (*mediav1.SetPinnedResponse, error) {
	n, err := s.Media.SetPinned(ctx, r.GetTenantId(), r.GetMediaIds(), r.GetPinned())
	if err != nil {
		return nil, toStatus(err)
	}
	return &mediav1.SetPinnedResponse{Updated: int32(n)}, nil
}

func kindFromProto(k mediav1.Kind) model.Kind {
	switch k {
	case mediav1.Kind_KIND_AVATAR:
		return model.KindAvatar
	case mediav1.Kind_KIND_IMAGE:
		return model.KindImage
	case mediav1.Kind_KIND_VIDEO:
		return model.KindVideo
	case mediav1.Kind_KIND_FILE:
		return model.KindFile
	}
	return ""
}

func kindToProto(k model.Kind) mediav1.Kind {
	switch k {
	case model.KindAvatar:
		return mediav1.Kind_KIND_AVATAR
	case model.KindImage:
		return mediav1.Kind_KIND_IMAGE
	case model.KindVideo:
		return mediav1.Kind_KIND_VIDEO
	case model.KindFile:
		return mediav1.Kind_KIND_FILE
	}
	return mediav1.Kind_KIND_UNSPECIFIED
}

func statusToProto(s model.Status) mediav1.Status {
	switch s {
	case model.StatusPending:
		return mediav1.Status_STATUS_PENDING
	case model.StatusProcessing:
		return mediav1.Status_STATUS_PROCESSING
	case model.StatusReady:
		return mediav1.Status_STATUS_READY
	case model.StatusFailed:
		return mediav1.Status_STATUS_FAILED
	case model.StatusDeleted:
		return mediav1.Status_STATUS_DELETED
	}
	return mediav1.Status_STATUS_UNSPECIFIED
}

func toProto(v service.View, urlsExpire time.Time) *mediav1.Media {
	o := v.Object
	m := &mediav1.Media{Id: o.ID, Kind: kindToProto(o.Kind), Status: statusToProto(o.Status), ContentType: o.ContentType, SizeBytes: o.SizeBytes,
		Width: int32(o.Width), Height: int32(o.Height), DurationMs: int32(o.DurationMS), Filename: o.Filename, ErrorCode: o.ErrorCode, Urls: v.URLs}
	if len(v.URLs) > 0 && !urlsExpire.IsZero() {
		m.UrlsExpireAt = timestamppb.New(urlsExpire)
	}
	if o.ExpiresAt != nil {
		m.ExpiresAt = timestamppb.New(*o.ExpiresAt)
	}
	return m
}

// toStatus maps service errors to gRPC codes; unexpected errors become Internal without detail.
func toStatus(err error) error {
	var se *service.Error
	if errors.As(err, &se) {
		switch {
		case errors.Is(err, service.ErrInvalid):
			return status.Error(codes.InvalidArgument, se.Reason)
		case errors.Is(err, service.ErrNotFound):
			return status.Error(codes.NotFound, se.Reason)
		case errors.Is(err, service.ErrTooLarge):
			return status.Error(codes.ResourceExhausted, se.Reason)
		case errors.Is(err, service.ErrPrecondition):
			return status.Error(codes.FailedPrecondition, se.Reason)
		}
	}
	if errors.Is(err, context.Canceled) {
		return status.Error(codes.Canceled, "canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return status.Error(codes.DeadlineExceeded, "deadline exceeded")
	}
	return status.Error(codes.Internal, "internal error")
}

// Health answers GET /healthz with 200 when the database responds.
func Health(ping func(context.Context) error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if ping(ctx) != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})
	return mux
}

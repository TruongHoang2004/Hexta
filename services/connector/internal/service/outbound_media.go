package service

import (
	"context"
	"errors"
	"time"

	mediav1 "github.com/TruongHoang2004/Hexta/packages/shared/gen/go/media/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Outbound media limits. The URL is resolved before the attempt is claimed and must outlive the provider's fetch, so
// it is valid for an hour. A transient media failure leaves the intent for redelivery only within
// OutboundMediaRetryWindow of the intent's creation: the intent consumer is serial, so a longer wait would hold every
// later intent (text included) behind a media outage.
const (
	OutboundMediaURLTTL      = time.Hour
	OutboundMediaTimeout     = 3 * time.Second
	OutboundMediaRetryWindow = time.Minute
)

// Codes of a media_unavailable outcome. They never contain a URL, a file name or a gRPC message.
const (
	MediaCodeDisabled     = "media_disabled"
	MediaCodeNotFound     = "not_found"
	MediaCodeNotReady     = "not_ready"
	MediaCodeFailed       = "media_failed"
	MediaCodeKindMismatch = "kind_mismatch"
	MediaCodeNoURL        = "no_url"
	MediaCodeRejected     = "media_rejected_request"
	MediaCodeTransport    = "media_transport"
)

// MediaURLs resolves the presigned URL of an outbound attachment.
type MediaURLs interface {
	// SendURL returns a presigned GET URL (a bearer link: never log it) and the file name. A *MediaUnavailableError
	// is definitive; any other error is a transient media failure.
	SendURL(ctx context.Context, tenantID, mediaID, kind string) (url, filename string, err error)
}

// MediaUnavailableError is a definitive attachment failure; Code is one of the MediaCode constants.
type MediaUnavailableError struct{ Code string }

func (e *MediaUnavailableError) Error() string { return "media unavailable: " + e.Code }

// ErrMediaRetry means the media service was unreachable while the intent is still inside its retry window; the
// consumer redelivers the intent without a claimed attempt or a provider call.
var ErrMediaRetry = errors.New("outbound media temporarily unavailable")

// MediaReader is the part of the media service client the outbound path uses (mediav1.MediaServiceClient
// satisfies it).
type MediaReader interface {
	GetMedia(ctx context.Context, in *mediav1.GetMediaRequest, opts ...grpc.CallOption) (*mediav1.GetMediaResponse, error)
}

type outboundMediaSpec struct {
	kind    mediav1.Kind
	variant string
}

// outboundMediaSpecs maps an attachment kind to its stored kind and the variant that is sent: the resized "full"
// image, the untouched original video or file.
var outboundMediaSpecs = map[string]outboundMediaSpec{
	"image": {mediav1.Kind_KIND_IMAGE, "full"},
	"video": {mediav1.Kind_KIND_VIDEO, "original"},
	"file":  {mediav1.Kind_KIND_FILE, "original"},
}

// MediaSendURLs resolves outbound attachment URLs with media GetMedia.
type MediaSendURLs struct{ Media MediaReader }

func (m *MediaSendURLs) SendURL(ctx context.Context, tenantID, mediaID, kind string) (string, string, error) {
	spec, ok := outboundMediaSpecs[kind]
	if !ok {
		return "", "", &MediaUnavailableError{Code: MediaCodeKindMismatch}
	}
	res, err := m.Media.GetMedia(ctx, &mediav1.GetMediaRequest{TenantId: tenantID, MediaIds: []string{mediaID}, Variants: []string{spec.variant}, UrlTtlSeconds: int32(OutboundMediaURLTTL / time.Second)})
	if err != nil {
		switch status.Code(err) {
		case codes.NotFound:
			return "", "", &MediaUnavailableError{Code: MediaCodeNotFound}
		case codes.InvalidArgument, codes.FailedPrecondition, codes.PermissionDenied:
			return "", "", &MediaUnavailableError{Code: MediaCodeRejected}
		}
		// The gRPC error is not wrapped: its message is not part of any recorded outcome.
		return "", "", errors.New("media service call failed")
	}
	for _, o := range res.GetMedia() {
		if o.GetId() != mediaID {
			continue
		}
		switch {
		case o.GetStatus() == mediav1.Status_STATUS_DELETED:
			return "", "", &MediaUnavailableError{Code: MediaCodeNotFound}
		case o.GetStatus() == mediav1.Status_STATUS_FAILED:
			return "", "", &MediaUnavailableError{Code: MediaCodeFailed}
		case o.GetStatus() != mediav1.Status_STATUS_READY:
			return "", "", &MediaUnavailableError{Code: MediaCodeNotReady}
		case o.GetKind() != spec.kind:
			return "", "", &MediaUnavailableError{Code: MediaCodeKindMismatch}
		case o.GetUrls()[spec.variant] == "":
			return "", "", &MediaUnavailableError{Code: MediaCodeNoURL}
		}
		return o.GetUrls()[spec.variant], o.GetFilename(), nil
	}
	// Unknown ids and other tenants' ids are omitted from the response.
	return "", "", &MediaUnavailableError{Code: MediaCodeNotFound}
}

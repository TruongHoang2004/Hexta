// Package media is the API's client for the internal media service (hexta.media.v1.MediaService). The API reads
// attachment status and presigned URLs at read time and deletes replaced avatars; business authorization stays in
// the API, which names the tenant on every call.
package media

import (
	"context"
	"errors"
	"strings"
	"time"

	mediav1 "github.com/TruongHoang2004/Hexta/packages/shared/gen/go/media/v1"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/types"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// callTimeout bounds one unary RPC. Reads run on the Desk request path, so a slow media service degrades to
// "unavailable" attachments instead of a slow page.
const callTimeout = 2 * time.Second

// maxBatch is the media service's GetMedia and DeleteMedia id limit.
const maxBatch = 100

// URLTTL is the lifetime of the presigned GET URLs the Desk receives.
const URLTTL = 10 * time.Minute

// ErrUnavailable is the sanitized failure: unconfigured client, transport error or an unexpected RPC status.
var ErrUnavailable = types.ErrMediaUnavailable

// Client calls the media service with the shared internal token. A zero Client (no address) reports ErrUnavailable,
// so the API runs without media and attachments render as unavailable.
type Client struct {
	conn   *grpc.ClientConn
	client mediav1.MediaServiceClient
	token  string
}

// NewClient builds a client for host:port addr. An empty addr yields an unconfigured client. Transport is plaintext
// gRPC on the private service network, like the AI run client; TLS is not configured for this hop.
func NewClient(addr, token string) (*Client, error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return &Client{}, nil
	}
	if len(token) < 24 || strings.ContainsAny(addr, "/@?#") {
		return nil, errors.New("invalid internal media configuration")
	}
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, errors.New("invalid internal media configuration")
	}
	return &Client{conn: conn, client: mediav1.NewMediaServiceClient(conn), token: token}, nil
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

// Media reads the tenant's objects in batches of maxBatch. Ids the media service does not return (unknown, another
// tenant's) are absent. Any failed batch fails the whole read; the caller renders those attachments unavailable.
func (c *Client) Media(ctx context.Context, tenant string, ids, variants []string) (map[string]types.MediaView, error) {
	if c == nil || c.client == nil {
		return nil, ErrUnavailable
	}
	result := make(map[string]types.MediaView, len(ids))
	for start := 0; start < len(ids); start += maxBatch {
		batch := ids[start:min(start+maxBatch, len(ids))]
		call, cancel := c.call(ctx)
		response, err := c.client.GetMedia(call, &mediav1.GetMediaRequest{TenantId: tenant, MediaIds: batch, Variants: variants, UrlTtlSeconds: int32(URLTTL / time.Second)})
		cancel()
		if err != nil {
			return nil, ErrUnavailable
		}
		for _, item := range response.GetMedia() {
			result[item.GetId()] = view(item)
		}
	}
	return result, nil
}

// Delete marks the tenant's objects deleted; the media service removes their bytes.
func (c *Client) Delete(ctx context.Context, tenant string, ids []string) error {
	if c == nil || c.client == nil {
		return ErrUnavailable
	}
	for start := 0; start < len(ids); start += maxBatch {
		call, cancel := c.call(ctx)
		_, err := c.client.DeleteMedia(call, &mediav1.DeleteMediaRequest{TenantId: tenant, MediaIds: ids[start:min(start+maxBatch, len(ids))]})
		cancel()
		if err != nil {
			return ErrUnavailable
		}
	}
	return nil
}

// SetPinned holds the tenant's objects against retention, or releases them, and returns how many still exist.
func (c *Client) SetPinned(ctx context.Context, tenant string, ids []string, pinned bool) (int, error) {
	if c == nil || c.client == nil {
		return 0, ErrUnavailable
	}
	total := 0
	for start := 0; start < len(ids); start += maxBatch {
		call, cancel := c.call(ctx)
		response, err := c.client.SetPinned(call, &mediav1.SetPinnedRequest{TenantId: tenant, MediaIds: ids[start:min(start+maxBatch, len(ids))], Pinned: pinned})
		cancel()
		if err != nil {
			return 0, ErrUnavailable
		}
		total += int(response.GetUpdated())
	}
	return total, nil
}

// CreateUpload registers a staff upload and presigns its PUT. The media service is idempotent on key.
func (c *Client) CreateUpload(ctx context.Context, tenant, kind, key, filename, contentType string, size int64) (types.MediaUpload, error) {
	if c == nil || c.client == nil {
		return types.MediaUpload{}, ErrUnavailable
	}
	call, cancel := c.call(ctx)
	defer cancel()
	upload, err := c.client.CreateUpload(call, &mediav1.CreateUploadRequest{TenantId: tenant, Kind: protoKind(kind), IdempotencyKey: key, Filename: filename, ContentType: contentType, SizeBytes: size})
	if err != nil {
		return types.MediaUpload{}, mapError(err)
	}
	result := types.MediaUpload{MediaID: upload.GetMedia().GetId(), Kind: kind, PutURL: upload.GetPutUrl(), PutHeaders: map[string]string{}}
	for name, value := range upload.GetPutHeaders() {
		result.PutHeaders[name] = value
	}
	if upload.GetExpiresAt() != nil {
		result.ExpiresAt = upload.GetExpiresAt().AsTime()
	}
	return result, nil
}

// CompleteUpload checks the uploaded bytes and queues processing.
func (c *Client) CompleteUpload(ctx context.Context, tenant, id string) (types.MediaView, error) {
	if c == nil || c.client == nil {
		return types.MediaView{}, ErrUnavailable
	}
	call, cancel := c.call(ctx)
	defer cancel()
	m, err := c.client.CompleteUpload(call, &mediav1.CompleteUploadRequest{TenantId: tenant, MediaId: id})
	if err != nil {
		return types.MediaView{}, mapError(err)
	}
	return view(m), nil
}

// mapError keeps the outcomes callers act on and sanitizes everything else; RPC details never leave the adapter.
func mapError(err error) error {
	switch status.Code(err) {
	case codes.ResourceExhausted:
		return types.ErrMediaTooLarge
	case codes.NotFound:
		return types.ErrMediaNotFound
	case codes.FailedPrecondition, codes.InvalidArgument:
		return types.ErrMediaPrecondition
	}
	return ErrUnavailable
}

func protoKind(kind string) mediav1.Kind {
	switch kind {
	case "image":
		return mediav1.Kind_KIND_IMAGE
	case "video":
		return mediav1.Kind_KIND_VIDEO
	case "file":
		return mediav1.Kind_KIND_FILE
	}
	return mediav1.Kind_KIND_UNSPECIFIED
}

func view(m *mediav1.Media) types.MediaView {
	value := types.MediaView{Status: mediaStatus(m.GetStatus()), ContentType: m.GetContentType(), Filename: m.GetFilename(), SizeBytes: m.GetSizeBytes(), Width: m.GetWidth(), Height: m.GetHeight(), DurationMs: m.GetDurationMs()}
	// URLs are only meaningful for ready objects; anything else is dropped so a client never shows stale bytes.
	if value.Status == types.MediaReady && len(m.GetUrls()) > 0 {
		value.URLs = make(map[string]string, len(m.GetUrls()))
		for name, url := range m.GetUrls() {
			value.URLs[name] = url
		}
		if m.GetUrlsExpireAt() != nil {
			at := m.GetUrlsExpireAt().AsTime()
			value.URLsExpireAt = &at
		}
	}
	return value
}

func mediaStatus(s mediav1.Status) string {
	switch s {
	case mediav1.Status_STATUS_PENDING:
		return types.MediaPending
	case mediav1.Status_STATUS_PROCESSING:
		return types.MediaProcessing
	case mediav1.Status_STATUS_READY:
		return types.MediaReady
	case mediav1.Status_STATUS_FAILED:
		return types.MediaFailed
	case mediav1.Status_STATUS_DELETED:
		return types.MediaDeleted
	}
	return types.MediaUnavailable
}

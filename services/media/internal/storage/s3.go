// Package storage talks to the private Cloudflare R2 bucket through the S3 API. Objects are only ever served through
// short-lived presigned URLs.
package storage

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

var ErrNotFound = errors.New("object not found")

// ErrStorage hides provider error text (it can include keys and request ids) from callers and logs.
var ErrStorage = errors.New("object storage unavailable")

type Config struct {
	// Endpoint is https://<R2_ACCOUNT_ID>.r2.cloudflarestorage.com, or MEDIA_S3_ENDPOINT for tests and local runs.
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	// HTTPClient is optional (tests).
	HTTPClient *http.Client
}

// R2Endpoint returns the account's S3 API endpoint.
func R2Endpoint(accountID string) string {
	return "https://" + accountID + ".r2.cloudflarestorage.com"
}

type S3 struct {
	client  *s3.Client
	presign *s3.PresignClient
	bucket  string
}

func New(c Config) (*S3, error) {
	if c.Endpoint == "" || c.AccessKey == "" || c.SecretKey == "" || c.Bucket == "" {
		return nil, errors.New("incomplete object storage configuration")
	}
	opts := s3.Options{
		Region:       "auto",
		Credentials:  credentials.NewStaticCredentialsProvider(c.AccessKey, c.SecretKey, ""),
		BaseEndpoint: aws.String(c.Endpoint),
		UsePathStyle: true,
		// R2 and the test stub do not need the SDK's default CRC32 trailers.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if c.HTTPClient != nil {
		opts.HTTPClient = c.HTTPClient
	}
	client := s3.New(opts)
	return &S3{client: client, presign: s3.NewPresignClient(client), bucket: c.Bucket}, nil
}

// Per-call timeouts: an upload of up to 100 MB gets PutTimeout, metadata calls OpTimeout. A Get body is bounded by
// the caller's job deadline.
const (
	PutTimeout = 4 * time.Minute
	OpTimeout  = 30 * time.Second
)

// Put stores body (seekable, so the SDK can sign the payload) under key.
func (s *S3) Put(ctx context.Context, key, contentType string, body io.ReadSeeker, size int64) error {
	ctx, cancel := context.WithTimeout(ctx, PutTimeout)
	defer cancel()
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{Bucket: &s.bucket, Key: &key, Body: body, ContentLength: aws.Int64(size), ContentType: &contentType})
	if err != nil {
		return ErrStorage
	}
	return nil
}

// Head returns the stored size of key.
func (s *S3) Head(ctx context.Context, key string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, OpTimeout)
	defer cancel()
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		return 0, mapErr(err)
	}
	return aws.ToInt64(out.ContentLength), nil
}

// Get opens key for reading.
func (s *S3) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		return nil, mapErr(err)
	}
	return out.Body, nil
}

// Delete removes key; a missing key is not an error.
func (s *S3) Delete(ctx context.Context, key string) error {
	ctx, cancel := context.WithTimeout(ctx, OpTimeout)
	defer cancel()
	if _, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &s.bucket, Key: &key}); err != nil && !errors.Is(mapErr(err), ErrNotFound) {
		return ErrStorage
	}
	return nil
}

// DeletePrefix removes every key under prefix (one object's keys, at most a handful).
func (s *S3) DeletePrefix(ctx context.Context, prefix string) error {
	if prefix == "" || !strings.HasSuffix(prefix, "/") {
		return errors.New("refusing to delete an unbounded prefix")
	}
	pages := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{Bucket: &s.bucket, Prefix: &prefix})
	for pages.HasMorePages() {
		listCtx, cancel := context.WithTimeout(ctx, OpTimeout)
		page, err := pages.NextPage(listCtx)
		cancel()
		if err != nil {
			return ErrStorage
		}
		for _, o := range page.Contents {
			if err := s.Delete(ctx, aws.ToString(o.Key)); err != nil {
				return err
			}
		}
	}
	return nil
}

// GetOptions shape the presigned response. Files are always served as attachments.
type GetOptions struct {
	ContentType string
	Attachment  bool
	Filename    string
}

// PresignGet returns a GET URL valid for ttl.
func (s *S3) PresignGet(ctx context.Context, key string, ttl time.Duration, o GetOptions) (string, error) {
	in := &s3.GetObjectInput{Bucket: &s.bucket, Key: &key}
	if o.ContentType != "" {
		in.ResponseContentType = aws.String(o.ContentType)
	}
	if o.Attachment {
		in.ResponseContentDisposition = aws.String(ContentDisposition(o.Filename))
	}
	req, err := s.presign.PresignGetObject(ctx, in, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", ErrStorage
	}
	return req.URL, nil
}

// PresignPut returns a PUT URL valid for ttl that only accepts exactly size bytes of contentType, plus the headers
// the browser must send (Content-Length is set by the browser itself).
func (s *S3) PresignPut(ctx context.Context, key, contentType string, size int64, ttl time.Duration) (string, map[string]string, error) {
	req, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{Bucket: &s.bucket, Key: &key, ContentType: &contentType, ContentLength: aws.Int64(size)}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", nil, ErrStorage
	}
	headers := map[string]string{}
	for name, values := range req.SignedHeader {
		switch http.CanonicalHeaderKey(name) {
		case "Host", "Content-Length":
			continue
		}
		if len(values) > 0 {
			headers[http.CanonicalHeaderKey(name)] = values[0]
		}
	}
	return req.URL, headers, nil
}

// ContentDisposition builds an attachment header; the filename is optional and already sanitized.
func ContentDisposition(filename string) string {
	if filename == "" {
		return "attachment"
	}
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": filename}); v != "" {
		return v
	}
	return "attachment"
}

func mapErr(err error) error {
	var status interface{ HTTPStatusCode() int }
	if errors.As(err, &status) && status.HTTPStatusCode() == http.StatusNotFound {
		return ErrNotFound
	}
	return ErrStorage
}

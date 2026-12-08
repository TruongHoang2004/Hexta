// Package service implements the media use cases behind the gRPC API and the background worker.
package service

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/services/media/internal/fetch"
	"github.com/TruongHoang2004/Hexta/services/media/internal/model"
	"github.com/TruongHoang2004/Hexta/services/media/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/media/internal/secret"
	"github.com/TruongHoang2004/Hexta/services/media/internal/storage"
	"github.com/google/uuid"
)

// Errors map to gRPC codes in the transport: InvalidArgument, NotFound, ResourceExhausted, FailedPrecondition.
var (
	ErrInvalid      = errors.New("invalid argument")
	ErrNotFound     = errors.New("media not found")
	ErrTooLarge     = errors.New("over the size limit")
	ErrPrecondition = errors.New("failed precondition")
)

// Error carries a public, value-free reason for one of the sentinel errors above.
type Error struct {
	Kind   error
	Reason string
}

func (e *Error) Error() string { return e.Reason }
func (e *Error) Unwrap() error { return e.Kind }

func invalid(reason string) error { return &Error{Kind: ErrInvalid, Reason: reason} }

const (
	MaxBatch      = 100
	DefaultURLTTL = 600 * time.Second
	MinURLTTL     = 60 * time.Second
	MaxURLTTL     = 3600 * time.Second
	// SourceTTL bounds how long a sealed remote URL is kept; provider CDN links expire well before.
	SourceTTL = 24 * time.Hour
	// UploadTTL is the validity of a presigned PUT.
	UploadTTL = 15 * time.Minute
)

// ObjectStore is the R2 surface the service and worker need (storage.S3 in production).
type ObjectStore interface {
	Put(ctx context.Context, key, contentType string, body io.ReadSeeker, size int64) error
	Head(ctx context.Context, key string) (int64, error)
	Get(ctx context.Context, key string) (io.ReadCloser, error)
	Delete(ctx context.Context, key string) error
	DeletePrefix(ctx context.Context, prefix string) error
	PresignGet(ctx context.Context, key string, ttl time.Duration, o storage.GetOptions) (string, error)
	PresignPut(ctx context.Context, key, contentType string, size int64, ttl time.Duration) (string, map[string]string, error)
}

type Media struct {
	Store         *repository.Store
	Objects       ObjectStore
	Sealer        *secret.Sealer
	Policy        fetch.Policy
	RetentionDays int
	Now           func() time.Time
}

func (m *Media) now() time.Time {
	if m.Now != nil {
		return m.Now().UTC()
	}
	return time.Now().UTC()
}

func validTenant(tenantID string) error {
	if !model.ValidTenantID(tenantID) {
		return invalid("tenant_id is invalid")
	}
	return nil
}

func validKey(key string) error {
	if key == "" || len(key) > 128 {
		return invalid("idempotency_key must be 1-128 characters")
	}
	return nil
}

type IngestInput struct {
	TenantID       string
	Kind           model.Kind
	IdempotencyKey string
	URL            string
	FilenameHint   string
}

// IngestRemote registers a remote download job and returns at once with a pending object. Replays with the same
// idempotency key return the first object.
func (m *Media) IngestRemote(ctx context.Context, in IngestInput) (model.Object, error) {
	if err := validTenant(in.TenantID); err != nil {
		return model.Object{}, err
	}
	if !in.Kind.Valid() {
		return model.Object{}, invalid("kind is required")
	}
	if err := validKey(in.IdempotencyKey); err != nil {
		return model.Object{}, err
	}
	if _, err := m.Policy.Parse(in.URL); err != nil {
		return model.Object{}, invalid("url must be https on an allowed host")
	}
	now := m.now()
	o := model.Object{ID: uuid.NewString(), TenantID: in.TenantID, Kind: in.Kind, Source: model.SourceRemote, IdempotencyKey: in.IdempotencyKey, CreatedAt: now, ExpiresAt: model.ExpiresAt(in.Kind, now, m.RetentionDays)}
	if in.Kind == model.KindFile {
		o.Filename = model.SanitizeFilename(in.FilenameHint)
	}
	sealed, err := m.Sealer.Seal([]byte(in.URL), []byte(o.ID))
	if err != nil {
		return model.Object{}, err
	}
	stored, _, err := m.Store.Insert(ctx, repository.NewObject{Object: o, SourceCiphertext: sealed, SourceExpiresAt: now.Add(SourceTTL)})
	if err != nil {
		return model.Object{}, err
	}
	if stored.Kind != in.Kind || stored.Source != model.SourceRemote {
		return model.Object{}, &Error{Kind: ErrPrecondition, Reason: "idempotency_key was used for another object"}
	}
	return stored, nil
}

type UploadInput struct {
	TenantID       string
	Kind           model.Kind
	IdempotencyKey string
	Filename       string
	ContentType    string
	SizeBytes      int64
}

type Upload struct {
	Object    model.Object
	PutURL    string
	Headers   map[string]string
	ExpiresAt time.Time
}

// CreateUpload registers an upload and presigns a PUT that accepts exactly the declared size. The object is
// processed only after CompleteUpload; an upload never completed is removed after 24 hours.
func (m *Media) CreateUpload(ctx context.Context, in UploadInput) (Upload, error) {
	if err := validTenant(in.TenantID); err != nil {
		return Upload{}, err
	}
	if !in.Kind.Valid() || in.Kind == model.KindAvatar {
		return Upload{}, invalid("kind must be image, video or file")
	}
	if err := validKey(in.IdempotencyKey); err != nil {
		return Upload{}, err
	}
	if in.SizeBytes <= 0 {
		return Upload{}, invalid("size_bytes is required")
	}
	if in.SizeBytes > in.Kind.MaxBytes() {
		return Upload{}, &Error{Kind: ErrTooLarge, Reason: "size_bytes is over the limit for this kind"}
	}
	declared := strings.ToLower(strings.TrimSpace(in.ContentType))
	if declared == "" || len(declared) > 100 || strings.ContainsAny(declared, "\r\n") {
		declared = "application/octet-stream"
	}
	now := m.now()
	o := model.Object{ID: uuid.NewString(), TenantID: in.TenantID, Kind: in.Kind, Source: model.SourceUpload, IdempotencyKey: in.IdempotencyKey, SizeBytes: in.SizeBytes, CreatedAt: now, ExpiresAt: model.ExpiresAt(in.Kind, now, m.RetentionDays)}
	if in.Kind == model.KindFile {
		o.Filename = model.SanitizeFilename(in.Filename)
	}
	staging := model.Variant{Name: model.VariantOriginal, Key: model.UploadKey(o.TenantID, o.ID, now), ContentType: declared, SizeBytes: in.SizeBytes}
	stored, _, err := m.Store.Insert(ctx, repository.NewObject{Object: o, Deferred: true, StagingVariant: &staging})
	if err != nil {
		return Upload{}, err
	}
	if stored.Kind != in.Kind || stored.Source != model.SourceUpload || stored.SizeBytes != in.SizeBytes {
		return Upload{}, &Error{Kind: ErrPrecondition, Reason: "idempotency_key was used for another object"}
	}
	if stored.Status != model.StatusPending {
		return Upload{}, &Error{Kind: ErrPrecondition, Reason: "upload is no longer pending"}
	}
	key := model.UploadKey(stored.TenantID, stored.ID, stored.CreatedAt)
	putURL, headers, err := m.Objects.PresignPut(ctx, key, declared, stored.SizeBytes, UploadTTL)
	if err != nil {
		return Upload{}, err
	}
	return Upload{Object: stored, PutURL: putURL, Headers: headers, ExpiresAt: now.Add(UploadTTL)}, nil
}

// CompleteUpload checks that the uploaded object exists with the declared size and queues it for processing.
// Completing twice returns the current object.
func (m *Media) CompleteUpload(ctx context.Context, tenantID, id string) (model.Object, error) {
	if err := validTenant(tenantID); err != nil {
		return model.Object{}, err
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return model.Object{}, invalid("media_id is invalid")
	}
	id = parsed.String()
	o, err := m.Store.GetOne(ctx, tenantID, id)
	if errors.Is(err, repository.ErrNotFound) {
		return model.Object{}, &Error{Kind: ErrNotFound, Reason: "media not found"}
	}
	if err != nil {
		return model.Object{}, err
	}
	if o.Source != model.SourceUpload {
		return model.Object{}, &Error{Kind: ErrPrecondition, Reason: "media is not an upload"}
	}
	if o.Status != model.StatusPending {
		return o, nil
	}
	size, err := m.Objects.Head(ctx, model.UploadKey(o.TenantID, o.ID, o.CreatedAt))
	if errors.Is(err, storage.ErrNotFound) {
		return model.Object{}, &Error{Kind: ErrPrecondition, Reason: "upload not received"}
	}
	if err != nil {
		return model.Object{}, err
	}
	if size != o.SizeBytes {
		return model.Object{}, &Error{Kind: ErrPrecondition, Reason: "uploaded size differs from the declared size"}
	}
	if _, err := m.Store.ReleaseUpload(ctx, tenantID, id); err != nil {
		return model.Object{}, err
	}
	return m.Store.GetOne(ctx, tenantID, id)
}

// View is an object with presigned URLs (ready objects only).
type View struct {
	Object model.Object
	URLs   map[string]string
}

type GetInput struct {
	TenantID string
	IDs      []string
	Variants []string
	TTL      time.Duration
}

// ClampTTL applies the URL lifetime bounds: default 10 minutes, between 1 minute and 1 hour.
func ClampTTL(ttl time.Duration) time.Duration {
	switch {
	case ttl <= 0:
		return DefaultURLTTL
	case ttl < MinURLTTL:
		return MinURLTTL
	case ttl > MaxURLTTL:
		return MaxURLTTL
	}
	return ttl
}

// normalizeIDs validates 1-100 UUIDs and returns them in canonical form.
func normalizeIDs(ids []string) ([]string, error) {
	if len(ids) == 0 || len(ids) > MaxBatch {
		return nil, invalid("media_ids must hold 1-100 ids")
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		u, err := uuid.Parse(id)
		if err != nil {
			return nil, invalid("media_ids holds an invalid id")
		}
		out[i] = u.String()
	}
	return out, nil
}

// Get returns the tenant's objects in request order; unknown ids and other tenants' ids are omitted. Ready objects
// carry presigned GET URLs for the requested variants (all when none are named).
func (m *Media) Get(ctx context.Context, in GetInput) ([]View, time.Time, error) {
	if err := validTenant(in.TenantID); err != nil {
		return nil, time.Time{}, err
	}
	ids, err := normalizeIDs(in.IDs)
	if err != nil {
		return nil, time.Time{}, err
	}
	for _, v := range in.Variants {
		if !model.ValidVariant(v) {
			return nil, time.Time{}, invalid("variants holds an unknown name")
		}
	}
	ttl := ClampTTL(in.TTL)
	expires := m.now().Add(ttl)
	objects, err := m.Store.Get(ctx, in.TenantID, ids)
	if err != nil {
		return nil, time.Time{}, err
	}
	byID := make(map[string]model.Object, len(objects))
	for _, o := range objects {
		byID[o.ID] = o
	}
	views := make([]View, 0, len(objects))
	seen := map[string]bool{}
	for _, id := range ids {
		o, ok := byID[id]
		if !ok || seen[o.ID] {
			continue
		}
		seen[o.ID] = true
		v := View{Object: o}
		if o.Status == model.StatusReady {
			v.URLs = map[string]string{}
			for _, variant := range o.Variants {
				if len(in.Variants) > 0 && !slices.Contains(in.Variants, variant.Name) {
					continue
				}
				opts := storage.GetOptions{ContentType: variant.ContentType}
				if o.Kind == model.KindFile {
					opts.Attachment, opts.Filename = true, o.Filename
				}
				u, err := m.Objects.PresignGet(ctx, variant.Key, ttl, opts)
				if err != nil {
					return nil, time.Time{}, err
				}
				v.URLs[variant.Name] = u
			}
		}
		views = append(views, v)
	}
	return views, expires, nil
}

// Delete marks the tenant's objects deleted; the worker removes their bytes.
func (m *Media) Delete(ctx context.Context, tenantID string, ids []string) (int, error) {
	if err := validTenant(tenantID); err != nil {
		return 0, err
	}
	ids, err := normalizeIDs(ids)
	if err != nil {
		return 0, err
	}
	return m.Store.MarkDeleted(ctx, tenantID, ids)
}

// SetPinned keeps the tenant's objects past their retention period, or releases them to it.
func (m *Media) SetPinned(ctx context.Context, tenantID string, ids []string, pinned bool) (int, error) {
	if err := validTenant(tenantID); err != nil {
		return 0, err
	}
	ids, err := normalizeIDs(ids)
	if err != nil {
		return 0, err
	}
	return m.Store.SetPinned(ctx, tenantID, ids, pinned)
}

// DeleteTenant marks every object of a workspace deleted.
func (m *Media) DeleteTenant(ctx context.Context, tenantID string) (int, error) {
	if err := validTenant(tenantID); err != nil {
		return 0, err
	}
	return m.Store.MarkTenantDeleted(ctx, tenantID)
}

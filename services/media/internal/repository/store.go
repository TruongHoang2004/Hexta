// Package repository persists media objects in the hexta_media database. No network I/O happens inside a
// transaction: jobs are leased with a fence, processed outside, then finished with a fenced UPDATE.
package repository

import (
	"context"
	"errors"
	"time"

	"github.com/TruongHoang2004/Hexta/services/media/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound  = errors.New("media not found")
	ErrLeaseLost = errors.New("lease lost")
)

type Store struct{ Pool *pgxpool.Pool }

const objectColumns = `o.id,o.tenant_id,o.kind,o.source,o.status,o.idempotency_key,COALESCE(o.content_type,''),COALESCE(o.size_bytes,0),
COALESCE(o.sha256,''),COALESCE(o.width,0),COALESCE(o.height,0),COALESCE(o.duration_ms,0),COALESCE(o.filename,''),COALESCE(o.error_code,''),
o.created_at,o.ready_at,o.expires_at,o.deleted_at`

func scanObject(row pgx.Row) (model.Object, error) {
	var o model.Object
	var kind, status string
	err := row.Scan(&o.ID, &o.TenantID, &kind, &o.Source, &status, &o.IdempotencyKey, &o.ContentType, &o.SizeBytes, &o.SHA256,
		&o.Width, &o.Height, &o.DurationMS, &o.Filename, &o.ErrorCode, &o.CreatedAt, &o.ReadyAt, &o.ExpiresAt, &o.DeletedAt)
	o.Kind, o.Status = model.Kind(kind), model.Status(status)
	return o, err
}

// NewObject is an object to register. SourceCiphertext is set for remote objects only.
type NewObject struct {
	model.Object
	SourceCiphertext []byte
	SourceExpiresAt  time.Time
	// Deferred keeps the job out of the queue until CompleteUpload.
	Deferred bool
	// StagingVariant records the upload key so a purge removes it even if the upload never completes.
	StagingVariant *model.Variant
}

// Insert registers an object idempotently on (tenant_id, idempotency_key). It returns the stored object and whether
// this call created it; a replay returns the first object and discards the new ciphertext.
func (s *Store) Insert(ctx context.Context, n NewObject) (model.Object, bool, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return model.Object{}, false, err
	}
	defer tx.Rollback(ctx)
	available := "now()"
	if n.Deferred {
		available = "'infinity'::timestamptz"
	}
	var filename, contentType *string
	if n.Filename != "" {
		filename = &n.Filename
	}
	if n.ContentType != "" {
		contentType = &n.ContentType
	}
	var size *int64
	if n.SizeBytes > 0 {
		size = &n.SizeBytes
	}
	tag, err := tx.Exec(ctx, `INSERT INTO media.objects(id,tenant_id,kind,source,status,idempotency_key,content_type,size_bytes,filename,available_at,created_at,updated_at,expires_at)
		VALUES($1,$2,$3,$4,'pending',$5,$6,$7,$8,`+available+`,$9,$9,$10) ON CONFLICT(tenant_id,idempotency_key) DO NOTHING`,
		n.ID, n.TenantID, string(n.Kind), n.Source, n.IdempotencyKey, contentType, size, filename, n.CreatedAt, n.ExpiresAt)
	if err != nil {
		return model.Object{}, false, err
	}
	created := tag.RowsAffected() == 1
	if created && n.SourceCiphertext != nil {
		if _, err = tx.Exec(ctx, `INSERT INTO media.remote_sources(object_id,url_ciphertext,expires_at) VALUES($1,$2,$3)`, n.ID, n.SourceCiphertext, n.SourceExpiresAt); err != nil {
			return model.Object{}, false, err
		}
	}
	if created && n.StagingVariant != nil {
		v := n.StagingVariant
		if _, err = tx.Exec(ctx, `INSERT INTO media.variants(object_id,name,r2_key,content_type,size_bytes) VALUES($1,$2,$3,$4,$5)`, n.ID, v.Name, v.Key, v.ContentType, v.SizeBytes); err != nil {
			return model.Object{}, false, err
		}
	}
	o, err := scanObject(tx.QueryRow(ctx, `SELECT `+objectColumns+` FROM media.objects o WHERE o.tenant_id=$1 AND o.idempotency_key=$2`, n.TenantID, n.IdempotencyKey))
	if err != nil {
		return model.Object{}, false, err
	}
	return o, created, tx.Commit(ctx)
}

// Get returns the tenant's objects among ids, with variants, in no particular order. Unknown ids and other
// tenants' ids are omitted.
func (s *Store) Get(ctx context.Context, tenantID string, ids []string) ([]model.Object, error) {
	rows, err := s.Pool.Query(ctx, `SELECT `+objectColumns+` FROM media.objects o WHERE o.tenant_id=$1 AND o.id=ANY($2::uuid[])`, tenantID, ids)
	if err != nil {
		return nil, err
	}
	objects, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (model.Object, error) { return scanObject(r) })
	if err != nil || len(objects) == 0 {
		return objects, err
	}
	index := make(map[string]int, len(objects))
	found := make([]string, len(objects))
	for i, o := range objects {
		index[o.ID], found[i] = i, o.ID
	}
	vrows, err := s.Pool.Query(ctx, `SELECT object_id,name,r2_key,content_type,size_bytes,COALESCE(width,0),COALESCE(height,0) FROM media.variants WHERE object_id=ANY($1::uuid[]) ORDER BY object_id,name`, found)
	if err != nil {
		return nil, err
	}
	defer vrows.Close()
	for vrows.Next() {
		var id string
		var v model.Variant
		if err := vrows.Scan(&id, &v.Name, &v.Key, &v.ContentType, &v.SizeBytes, &v.Width, &v.Height); err != nil {
			return nil, err
		}
		objects[index[id]].Variants = append(objects[index[id]].Variants, v)
	}
	return objects, vrows.Err()
}

// GetOne returns one of the tenant's objects or ErrNotFound.
func (s *Store) GetOne(ctx context.Context, tenantID, id string) (model.Object, error) {
	objects, err := s.Get(ctx, tenantID, []string{id})
	if err != nil {
		return model.Object{}, err
	}
	if len(objects) == 0 {
		return model.Object{}, ErrNotFound
	}
	return objects[0], nil
}

// ReleaseUpload queues a deferred upload for processing. It reports false when the object is not a deferred
// upload anymore (already completed, processed or deleted).
func (s *Store) ReleaseUpload(ctx context.Context, tenantID, id string) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `UPDATE media.objects SET available_at=now(),updated_at=now() WHERE tenant_id=$1 AND id=$2 AND source='upload' AND status='pending' AND available_at='infinity'`, tenantID, id)
	return tag.RowsAffected() == 1, err
}

// MarkDeleted marks the tenant's objects deleted and drops their pending sources. Bumping the fence makes any
// in-flight worker lose its lease; the purge loop removes the R2 keys.
func (s *Store) MarkDeleted(ctx context.Context, tenantID string, ids []string) (int, error) {
	return s.markDeleted(ctx, `tenant_id=$1 AND id=ANY($2::uuid[])`, tenantID, ids)
}

// SetPinned holds or releases the tenant's live objects against retention and returns how many it found.
func (s *Store) SetPinned(ctx context.Context, tenantID string, ids []string, pinned bool) (int, error) {
	tag, err := s.Pool.Exec(ctx, `UPDATE media.objects SET pinned=$3,updated_at=now() WHERE tenant_id=$1 AND id=ANY($2::uuid[]) AND status<>'deleted'`, tenantID, ids, pinned)
	return int(tag.RowsAffected()), err
}

// MarkTenantDeleted marks every object of a tenant deleted.
func (s *Store) MarkTenantDeleted(ctx context.Context, tenantID string) (int, error) {
	return s.markDeleted(ctx, `tenant_id=$1`, tenantID)
}

func (s *Store) markDeleted(ctx context.Context, where string, args ...any) (int, error) {
	var n int
	err := s.Pool.QueryRow(ctx, `WITH d AS (UPDATE media.objects SET status='deleted',deleted_at=now(),updated_at=now(),fence=fence+1,lease_until=NULL
		WHERE `+where+` AND status<>'deleted' RETURNING id), r AS (DELETE FROM media.remote_sources s USING d WHERE s.object_id=d.id)
		SELECT count(*) FROM d`, args...).Scan(&n)
	return n, err
}

// Job is a leased object.
type Job struct {
	ID               string
	TenantID         string
	Kind             model.Kind
	Source           string
	Filename         string
	CreatedAt        time.Time
	Fence            int64
	Attempts         int
	SourceCiphertext []byte
	SourceExpiresAt  time.Time
	// StagingKey is the uploaded object's key (uploads only).
	StagingKey string
}

// Claim leases the next due object of the given kinds. Expired leases are taken over; a lease that expired on the
// last attempt fails the object instead. It returns pgx.ErrNoRows when nothing is due.
func (s *Store) Claim(ctx context.Context, kinds []model.Kind, lease time.Duration) (Job, error) {
	names := make([]string, len(kinds))
	for i, k := range kinds {
		names[i] = string(k)
	}
	if _, err := s.Pool.Exec(ctx, `WITH f AS (UPDATE media.objects SET status='failed',error_code='attempts_exhausted',lease_until=NULL,updated_at=now()
		WHERE status='processing' AND lease_until<now() AND attempts>=$1 RETURNING id) DELETE FROM media.remote_sources s USING f WHERE s.object_id=f.id`, model.MaxAttempts); err != nil {
		return Job{}, err
	}
	var j Job
	var kind string
	err := s.Pool.QueryRow(ctx, `UPDATE media.objects SET status='processing',fence=fence+1,attempts=attempts+1,lease_until=now()+make_interval(secs=>$3),updated_at=now()
		WHERE id=(SELECT id FROM media.objects WHERE kind=ANY($1) AND attempts<$2 AND ((status='pending' AND available_at<=now()) OR (status='processing' AND lease_until<now()))
		ORDER BY available_at,id FOR UPDATE SKIP LOCKED LIMIT 1)
		RETURNING id,tenant_id,kind,source,COALESCE(filename,''),created_at,fence,attempts`, names, model.MaxAttempts, lease.Seconds()).
		Scan(&j.ID, &j.TenantID, &kind, &j.Source, &j.Filename, &j.CreatedAt, &j.Fence, &j.Attempts)
	if err != nil {
		return Job{}, err
	}
	j.Kind = model.Kind(kind)
	switch j.Source {
	case model.SourceRemote:
		err = s.Pool.QueryRow(ctx, `SELECT url_ciphertext,expires_at FROM media.remote_sources WHERE object_id=$1`, j.ID).Scan(&j.SourceCiphertext, &j.SourceExpiresAt)
	case model.SourceUpload:
		err = s.Pool.QueryRow(ctx, `SELECT r2_key FROM media.variants WHERE object_id=$1 AND name='original'`, j.ID).Scan(&j.StagingKey)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil // the worker fails the job as source_missing
	}
	return j, err
}

// Result is a processed object.
type Result struct {
	ContentType string
	SizeBytes   int64
	SHA256      string
	Width       int
	Height      int
	DurationMS  int
	ErrorCode   string
	Variants    []model.Variant
}

// Finish marks a leased object ready with its variants, replacing any earlier variant rows (an upload's staging
// row), and drops its remote source. It fails with ErrLeaseLost when the fence moved or the lease expired.
func (s *Store) Finish(ctx context.Context, j Job, r Result) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var errorCode *string
	if r.ErrorCode != "" {
		errorCode = &r.ErrorCode
	}
	tag, err := tx.Exec(ctx, `UPDATE media.objects SET status='ready',content_type=$3,size_bytes=$4,sha256=$5,width=NULLIF($6,0),height=NULLIF($7,0),
		duration_ms=NULLIF($8,0),error_code=$9,ready_at=now(),updated_at=now(),lease_until=NULL
		WHERE id=$1 AND fence=$2 AND status='processing' AND lease_until>now()`,
		j.ID, j.Fence, r.ContentType, r.SizeBytes, r.SHA256, r.Width, r.Height, r.DurationMS, errorCode)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrLeaseLost
	}
	if _, err = tx.Exec(ctx, `DELETE FROM media.variants WHERE object_id=$1`, j.ID); err != nil {
		return err
	}
	for _, v := range r.Variants {
		if _, err = tx.Exec(ctx, `INSERT INTO media.variants(object_id,name,r2_key,content_type,size_bytes,width,height) VALUES($1,$2,$3,$4,$5,NULLIF($6,0),NULLIF($7,0))`,
			j.ID, v.Name, v.Key, v.ContentType, v.SizeBytes, v.Width, v.Height); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `DELETE FROM media.remote_sources WHERE object_id=$1`, j.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Fail records a failed attempt. A permanent failure or the last attempt makes the object failed and drops its
// remote source; otherwise it is retried after an exponential backoff (15s doubling, at most 10 minutes). It
// returns whether the object is now failed.
func (s *Store) Fail(ctx context.Context, j Job, code string, permanent bool) (bool, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var status string
	err = tx.QueryRow(ctx, `UPDATE media.objects SET status=CASE WHEN $3 OR attempts>=$5 THEN 'failed' ELSE 'pending' END,error_code=$4,lease_until=NULL,updated_at=now(),
		available_at=now()+make_interval(secs=>LEAST(600,15*power(2,GREATEST(attempts-1,0)))::int)
		WHERE id=$1 AND fence=$2 AND status='processing' AND lease_until>now() RETURNING status`, j.ID, j.Fence, permanent, code, model.MaxAttempts).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrLeaseLost
	}
	if err != nil {
		return false, err
	}
	failed := status == string(model.StatusFailed)
	if failed {
		if _, err = tx.Exec(ctx, `DELETE FROM media.remote_sources WHERE object_id=$1`, j.ID); err != nil {
			return false, err
		}
	}
	return failed, tx.Commit(ctx)
}

// Status returns an object's current status regardless of tenant (worker use only).
func (s *Store) Status(ctx context.Context, id string) (model.Status, error) {
	var status string
	err := s.Pool.QueryRow(ctx, `SELECT status FROM media.objects WHERE id=$1`, id).Scan(&status)
	return model.Status(status), err
}

// Sweep marks at most limit objects deleted that are due under the cutoffs (see model.Cutoffs.Due).
func (s *Store) Sweep(ctx context.Context, c model.Cutoffs, limit int) (int, error) {
	var n int
	err := s.Pool.QueryRow(ctx, `WITH due AS (SELECT id FROM media.objects WHERE status<>'deleted' AND ((expires_at<=$1 AND NOT pinned) OR (status='pending' AND created_at<$2) OR (status='failed' AND updated_at<$3))
		ORDER BY id LIMIT $4 FOR UPDATE SKIP LOCKED),
		d AS (UPDATE media.objects o SET status='deleted',deleted_at=now(),updated_at=now(),fence=o.fence+1,lease_until=NULL FROM due WHERE o.id=due.id RETURNING o.id),
		r AS (DELETE FROM media.remote_sources s USING d WHERE s.object_id=d.id)
		SELECT count(*) FROM d`, c.Expired, c.StalePending, c.StaleFailed, limit).Scan(&n)
	return n, err
}

// Purgeable is a deleted or failed object whose R2 prefix may still hold keys.
type Purgeable struct {
	ID        string
	TenantID  string
	CreatedAt time.Time
}

// PurgeCandidates lists deleted and failed objects not purged yet, least recently attempted first.
func (s *Store) PurgeCandidates(ctx context.Context, limit int) ([]Purgeable, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id,tenant_id,created_at FROM media.objects WHERE (status='deleted' OR status='failed') AND purged_at IS NULL ORDER BY updated_at,id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Purgeable, error) {
		var p Purgeable
		err := r.Scan(&p.ID, &p.TenantID, &p.CreatedAt)
		return p, err
	})
}

// Purged records that the object's prefix is empty and drops its variant rows.
func (s *Store) Purged(ctx context.Context, id string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE media.objects SET purged_at=now() WHERE id=$1 AND (status='deleted' OR status='failed') AND purged_at IS NULL`, id)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM media.variants WHERE object_id=$1`, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PurgeDeferred moves a failed purge to the back of the queue; the purge loop retries it later.
func (s *Store) PurgeDeferred(ctx context.Context, id string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE media.objects SET updated_at=now() WHERE id=$1 AND purged_at IS NULL`, id)
	return err
}

// Repurge queues a deleted or failed object for another purge, for keys a stale worker may have written after an
// earlier purge.
func (s *Store) Repurge(ctx context.Context, id string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE media.objects SET purged_at=NULL,updated_at=now() WHERE id=$1 AND (status='deleted' OR status='failed')`, id)
	return err
}

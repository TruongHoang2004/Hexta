package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/TruongHoang2004/Hexta/services/media/internal/fetch"
	"github.com/TruongHoang2004/Hexta/services/media/internal/imaging"
	"github.com/TruongHoang2004/Hexta/services/media/internal/model"
	"github.com/TruongHoang2004/Hexta/services/media/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/media/internal/secret"
	"github.com/TruongHoang2004/Hexta/services/media/internal/sniff"
	"github.com/TruongHoang2004/Hexta/services/media/internal/video"
	"github.com/jackc/pgx/v5"
)

// Lanes: images and avatars run two at a time; videos and files (up to 100 MB on the /tmp tmpfs) one at a time.
var (
	ImageKinds = []model.Kind{model.KindImage, model.KindAvatar}
	LargeKinds = []model.Kind{model.KindVideo, model.KindFile}
)

const (
	// Lease covers the longest download (fetch.TransferTimeout), two 30s ffmpeg runs and the R2 uploads.
	Lease = 10 * time.Minute
	// JobTimeout ends processing before the lease expires, so a slow job fails its attempt instead of racing a
	// takeover.
	JobTimeout   = Lease - 30*time.Second
	posterMax    = 1280
	purgeBatch   = 50
	sweepBatch   = 500
	posterFailed = "poster_unavailable"
)

var (
	imageSpecs  = []imaging.Spec{{Name: model.VariantFull, Max: 2048}, {Name: model.VariantThumb, Max: 320}}
	avatarSpecs = []imaging.Spec{{Name: model.VariantFull, Max: 2048}, {Name: model.VariantThumb, Max: 320}, {Name: model.VariantSmall, Max: 64}}
)

type Worker struct {
	Store   *repository.Store
	Objects ObjectStore
	Sealer  *secret.Sealer
	Fetcher *fetch.Fetcher
	Video   *video.Tool
	TempDir string
	Log     *slog.Logger
}

// jobError is a classified processing failure; only its code is stored and logged.
type jobError struct {
	code      string
	permanent bool
}

func (e *jobError) Error() string { return e.code }

func permanent(code string) error { return &jobError{code: code, permanent: true} }
func retryable(code string) error { return &jobError{code: code} }

func (w *Worker) log() *slog.Logger {
	if w.Log != nil {
		return w.Log
	}
	return slog.Default()
}

// RunLane processes due jobs of kinds with n goroutines until ctx ends, polling every second when idle.
func (w *Worker) RunLane(ctx context.Context, kinds []model.Kind, n int) {
	done := make(chan struct{}, n)
	for i := 0; i < n; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				for {
					worked, err := w.ProcessOne(ctx, kinds)
					if err != nil || !worked || ctx.Err() != nil {
						break
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	for i := 0; i < n; i++ {
		<-done
	}
}

// ProcessOne leases and processes one due job. It reports whether a job was found.
func (w *Worker) ProcessOne(ctx context.Context, kinds []model.Kind) (bool, error) {
	job, err := w.Store.Claim(ctx, kinds, Lease)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	jobCtx, cancel := context.WithTimeout(ctx, JobTimeout)
	result, perr := w.process(jobCtx, job)
	timedOut := jobCtx.Err() != nil && ctx.Err() == nil
	cancel()
	if perr != nil && timedOut {
		perr = retryable("job_timeout")
	}
	if perr == nil {
		err = w.Store.Finish(ctx, job, result)
		if err == nil {
			if job.Source == model.SourceUpload && job.StagingKey != "" {
				// The staging key sits under the object's prefix, so a failed delete is retried by the purge
				// when the object is deleted (retention or DeleteMedia).
				if w.Objects.Delete(ctx, job.StagingKey) != nil {
					w.log().Warn("media staging delete failed", "object_id", job.ID)
				}
			}
			return true, nil
		}
		if errors.Is(err, repository.ErrLeaseLost) {
			w.afterLeaseLost(ctx, job)
			return true, nil
		}
		perr = retryable("finish_failed")
	}
	var je *jobError
	if !errors.As(perr, &je) {
		je = &jobError{code: "processing_failed"}
	}
	failed, err := w.Store.Fail(ctx, job, je.code, je.permanent)
	if errors.Is(err, repository.ErrLeaseLost) {
		w.afterLeaseLost(ctx, job)
		return true, nil
	}
	if err != nil {
		return true, err
	}
	if failed {
		// Keys uploaded before the failure (and an upload's staging key) are removed by the purge loop.
		w.log().Warn("media failed", "object_id", job.ID, "code", je.code, "attempt", job.Attempts)
	} else {
		w.log().Info("media retry", "object_id", job.ID, "code", je.code, "attempt", job.Attempts)
	}
	return true, nil
}

// afterLeaseLost queues another purge when the object was deleted or failed meanwhile: this stale worker may have
// written keys after an earlier purge.
func (w *Worker) afterLeaseLost(ctx context.Context, job repository.Job) {
	status, err := w.Store.Status(ctx, job.ID)
	if err == nil && (status == model.StatusDeleted || status == model.StatusFailed) {
		err = w.Store.Repurge(ctx, job.ID)
	}
	if err != nil {
		w.log().Error("media lease-loss cleanup failed", "object_id", job.ID)
	}
}

func (w *Worker) process(ctx context.Context, job repository.Job) (repository.Result, error) {
	dir := w.TempDir
	if dir == "" {
		dir = os.TempDir()
	}
	tmp, err := os.CreateTemp(dir, "media-*")
	if err != nil {
		return repository.Result{}, retryable("temp_unavailable")
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	hash := sha256.New()
	size, err := w.download(ctx, job, io.MultiWriter(tmp, hash))
	if err != nil {
		return repository.Result{}, err
	}
	if size == 0 {
		return repository.Result{}, permanent("empty")
	}
	head := make([]byte, sniff.HeadSize)
	n, _ := tmp.ReadAt(head, 0)
	head = head[:n]
	r := repository.Result{SizeBytes: size, SHA256: hex.EncodeToString(hash.Sum(nil))}
	switch {
	case job.Kind.IsImage():
		return w.processImage(ctx, job, tmp, head, r)
	case job.Kind == model.KindVideo:
		return w.processVideo(ctx, job, tmp, head, r)
	default:
		r.ContentType = sniff.File(head)
		v, err := w.putFile(ctx, job, tmp, model.VariantOriginal, r.ContentType, size)
		if err != nil {
			return r, err
		}
		r.Variants = []model.Variant{v}
		return r, nil
	}
}

// download writes the source bytes to dst, capped at the kind's limit.
func (w *Worker) download(ctx context.Context, job repository.Job, dst io.Writer) (int64, error) {
	max := job.Kind.MaxBytes()
	switch job.Source {
	case model.SourceRemote:
		if job.SourceCiphertext == nil {
			return 0, permanent("source_missing")
		}
		if !job.SourceExpiresAt.After(time.Now()) {
			return 0, permanent("source_expired")
		}
		raw, err := w.Sealer.Open(job.SourceCiphertext, w.Sealer.Version, []byte(job.ID))
		if err != nil {
			return 0, permanent("source_unreadable")
		}
		n, err := w.Fetcher.Fetch(ctx, string(raw), max, dst)
		if err != nil {
			var fe *fetch.Error
			if errors.As(err, &fe) {
				return n, &jobError{code: fe.Code, permanent: !fe.Retry}
			}
			return n, retryable("download_failed")
		}
		return n, nil
	case model.SourceUpload:
		if job.StagingKey == "" {
			return 0, permanent("source_missing")
		}
		body, err := w.Objects.Get(ctx, job.StagingKey)
		if err != nil {
			return 0, retryable("storage_read_failed")
		}
		defer body.Close()
		n, err := io.Copy(dst, io.LimitReader(body, max+1))
		if err != nil {
			return n, retryable("storage_read_failed")
		}
		if n > max {
			return n, permanent("too_large")
		}
		return n, nil
	}
	return 0, permanent("source_missing")
}

func (w *Worker) processImage(ctx context.Context, job repository.Job, f *os.File, head []byte, r repository.Result) (repository.Result, error) {
	r.ContentType = sniff.Detect(head)
	if !sniff.IsImage(r.ContentType) {
		return r, permanent("unsupported_type")
	}
	data, err := os.ReadFile(f.Name())
	if err != nil {
		return r, retryable("temp_unavailable")
	}
	specs := imageSpecs
	if job.Kind == model.KindAvatar {
		specs = avatarSpecs
	}
	out, err := imaging.Process(ctx, data, specs)
	switch {
	case errors.Is(err, imaging.ErrTooManyPixels):
		return r, permanent("too_many_pixels")
	case err != nil:
		return r, permanent("decode_failed")
	}
	r.Width, r.Height = out.Width, out.Height
	for _, e := range out.Variants {
		v := model.Variant{Name: e.Name, Key: model.Key(job.TenantID, job.ID, job.CreatedAt, e.Name, "jpg"), ContentType: sniff.JPEG, SizeBytes: int64(len(e.Data)), Width: e.Width, Height: e.Height}
		if err := w.Objects.Put(ctx, v.Key, v.ContentType, bytes.NewReader(e.Data), v.SizeBytes); err != nil {
			return r, retryable("storage_write_failed")
		}
		r.Variants = append(r.Variants, v)
	}
	return r, nil
}

func (w *Worker) processVideo(ctx context.Context, job repository.Job, f *os.File, head []byte, r repository.Result) (repository.Result, error) {
	r.ContentType = sniff.Detect(head)
	if !sniff.IsVideo(r.ContentType) {
		return r, permanent("unsupported_type")
	}
	original, err := w.putFile(ctx, job, f, model.VariantOriginal, r.ContentType, r.SizeBytes)
	if err != nil {
		return r, err
	}
	r.Variants = []model.Variant{original}
	// The original is kept even without a probe or poster; the missing poster is recorded in error_code.
	if !w.Video.Available() {
		r.ErrorCode = posterFailed
		return r, nil
	}
	// ffprobe/ffmpeg decode frames, so they share the process-wide decode slot with image decodes.
	release, err := imaging.Acquire(ctx)
	if err != nil {
		return r, retryable("job_timeout")
	}
	info, err := w.Video.Probe(ctx, f.Name(), r.ContentType)
	release()
	if err == nil {
		r.Width, r.Height, r.DurationMS = info.Width, info.Height, info.DurationMS
		original.Width, original.Height = info.Width, info.Height
		r.Variants[0] = original
	}
	poster, err := w.poster(ctx, job, f.Name(), r.ContentType)
	if err != nil {
		var je *jobError
		if errors.As(err, &je) && !je.permanent {
			return r, err
		}
		r.ErrorCode = posterFailed
		return r, nil
	}
	r.Variants = append(r.Variants, poster)
	return r, nil
}

func (w *Worker) poster(ctx context.Context, job repository.Job, path, contentType string) (model.Variant, error) {
	frame := path + ".poster.jpg"
	defer os.Remove(frame)
	release, err := imaging.Acquire(ctx)
	if err != nil {
		return model.Variant{}, retryable("job_timeout")
	}
	err = w.Video.Poster(ctx, path, contentType, frame)
	release()
	if err != nil {
		return model.Variant{}, permanent(posterFailed)
	}
	data, err := os.ReadFile(frame)
	if err != nil {
		return model.Variant{}, permanent(posterFailed)
	}
	out, err := imaging.Process(ctx, data, []imaging.Spec{{Name: model.VariantPoster, Max: posterMax}})
	if err != nil {
		return model.Variant{}, permanent(posterFailed)
	}
	e := out.Variants[0]
	v := model.Variant{Name: model.VariantPoster, Key: model.Key(job.TenantID, job.ID, job.CreatedAt, model.VariantPoster, "jpg"), ContentType: sniff.JPEG, SizeBytes: int64(len(e.Data)), Width: e.Width, Height: e.Height}
	if err := w.Objects.Put(ctx, v.Key, v.ContentType, bytes.NewReader(e.Data), v.SizeBytes); err != nil {
		return model.Variant{}, retryable("storage_write_failed")
	}
	return v, nil
}

func (w *Worker) putFile(ctx context.Context, job repository.Job, f *os.File, name, contentType string, size int64) (model.Variant, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return model.Variant{}, retryable("temp_unavailable")
	}
	v := model.Variant{Name: name, Key: model.Key(job.TenantID, job.ID, job.CreatedAt, name, sniff.Ext(contentType)), ContentType: contentType, SizeBytes: size}
	if err := w.Objects.Put(ctx, v.Key, contentType, f, size); err != nil {
		return model.Variant{}, retryable("storage_write_failed")
	}
	return v, nil
}

// Purge removes every R2 key under the prefix of deleted and failed objects, one batch at a time, and marks them
// purged. A failed removal is moved to the back of the queue and retried by a later run. It returns how many
// objects were purged and how many failed.
func (w *Worker) Purge(ctx context.Context) (purged, failed int, err error) {
	items, err := w.Store.PurgeCandidates(ctx, purgeBatch)
	if err != nil {
		return 0, 0, err
	}
	for _, p := range items {
		if err := w.Objects.DeletePrefix(ctx, model.Prefix(p.TenantID, p.ID, p.CreatedAt)); err != nil {
			failed++
			if err := w.Store.PurgeDeferred(ctx, p.ID); err != nil {
				return purged, failed, err
			}
			continue
		}
		if err := w.Store.Purged(ctx, p.ID); err != nil {
			return purged, failed, err
		}
		purged++
	}
	return purged, failed, nil
}

// Sweep applies retention and garbage collection: expired objects, stale pending objects and old failures.
func (w *Worker) Sweep(ctx context.Context, now time.Time) (int, error) {
	total := 0
	cutoffs := model.SweepCutoffs(now)
	for {
		n, err := w.Store.Sweep(ctx, cutoffs, sweepBatch)
		total += n
		if err != nil || n < sweepBatch {
			return total, err
		}
	}
}

// RunMaintenance runs the retention sweep at start and then daily, and purges deleted objects' bytes every 30s.
func (w *Worker) RunMaintenance(ctx context.Context) {
	purge := time.NewTicker(30 * time.Second)
	defer purge.Stop()
	sweep := time.NewTicker(24 * time.Hour)
	defer sweep.Stop()
	runSweep := func() {
		if n, err := w.Sweep(ctx, time.Now()); err != nil {
			w.log().Error("media retention sweep failed")
		} else if n > 0 {
			w.log().Info("media retention sweep", "deleted", n)
		}
	}
	runSweep()
	for {
		select {
		case <-ctx.Done():
			return
		case <-sweep.C:
			runSweep()
		case <-purge.C:
			for {
				n, failed, err := w.Purge(ctx)
				if failed > 0 {
					w.log().Warn("media purge deferred", "objects", failed)
				}
				if err != nil {
					w.log().Error("media purge failed")
					break
				}
				if n < purgeBatch || failed > 0 {
					break
				}
			}
		}
	}
}

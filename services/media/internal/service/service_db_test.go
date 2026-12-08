package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/media/internal/fetch"
	"github.com/TruongHoang2004/Hexta/services/media/internal/model"
	"github.com/TruongHoang2004/Hexta/services/media/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/media/internal/secret"
	"github.com/TruongHoang2004/Hexta/services/media/internal/storage"
	"github.com/TruongHoang2004/Hexta/services/media/internal/testutil"
	"github.com/TruongHoang2004/Hexta/services/media/internal/video"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fixture wires the service and worker to an Atlas-migrated disposable database (MEDIA_TEST_DATABASE_URL, database
// name media_fixture), a fake S3 server and an httptest remote. httptest is plain http on loopback, so the policy
// allows it and the worker gets the test server's transport instead of the hardened one.
type fixture struct {
	media  *Media
	worker *Worker
	store  *repository.Store
	stub   *testutil.S3Stub
	remote *httptest.Server
	tenant string
	hits   atomic.Int32
	pages  map[string][]byte
	status map[string]int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dsn := os.Getenv("MEDIA_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("migrated isolated MEDIA_TEST_DATABASE_URL required")
	}
	if !strings.Contains(dsn, "/media_fixture?") {
		t.Fatal("test fixture database required (database name media_fixture)")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal("test pool")
	}
	t.Cleanup(pool.Close)
	// The worker claims any due object, so every test starts from an empty fixture database.
	if _, err := pool.Exec(context.Background(), "DELETE FROM media.objects"); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	sealer, err := secret.NewSealer(hex.EncodeToString(key), 1)
	if err != nil {
		t.Fatal(err)
	}
	stub := testutil.NewS3Stub(t, "media-test")
	objects, err := storage.New(storage.Config{Endpoint: stub.Server.URL, AccessKey: "test-access", SecretKey: "test-secret", Bucket: "media-test"})
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{store: &repository.Store{Pool: pool}, stub: stub, tenant: uuid.NewString(), pages: map[string][]byte{}, status: map[string]int{}}
	f.remote = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		if code := f.status[r.URL.Path]; code != 0 {
			w.WriteHeader(code)
			return
		}
		body, ok := f.pages[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(f.remote.Close)
	policy := fetch.Policy{Hosts: []string{"127.0.0.1"}, AllowHTTP: true}
	f.media = &Media{Store: f.store, Objects: objects, Sealer: sealer, Policy: policy, RetentionDays: 180}
	f.worker = &Worker{Store: f.store, Objects: objects, Sealer: sealer, Fetcher: fetch.NewWithTransport(policy, f.remote.Client().Transport),
		Video: video.New("/nonexistent/ffprobe", "/nonexistent/ffmpeg"), TempDir: t.TempDir()}
	return f
}

func (f *fixture) ingest(t *testing.T, kind model.Kind, path, filename string) model.Object {
	t.Helper()
	o, err := f.media.IngestRemote(context.Background(), IngestInput{TenantID: f.tenant, Kind: kind, IdempotencyKey: "k:" + path, URL: f.remote.URL + path + "?token=bot-secret-token", FilenameHint: filename})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func (f *fixture) process(t *testing.T, kinds []model.Kind) {
	t.Helper()
	worked, err := f.worker.ProcessOne(context.Background(), kinds)
	if err != nil || !worked {
		t.Fatal("expected one job", worked, err)
	}
}

func (f *fixture) get(t *testing.T, id string) View {
	t.Helper()
	views, _, err := f.media.Get(context.Background(), GetInput{TenantID: f.tenant, IDs: []string{id}})
	if err != nil || len(views) != 1 {
		t.Fatal("get", len(views), err)
	}
	return views[0]
}

func (f *fixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.store.Pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func download(t *testing.T, raw string) (*http.Response, []byte) {
	t.Helper()
	resp, err := http.Get(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatal("presigned GET", resp.StatusCode)
	}
	return resp, body
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0x80
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestRemoteImageLifecycle(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.pages["/photo"] = pngBytes(t, 2400, 1200)
	o := f.ingest(t, model.KindImage, "/photo", "ignored.png")
	if o.Status != model.StatusPending || o.Filename != "" || o.ExpiresAt == nil {
		t.Fatal("pending object", o.Status, o.Filename)
	}
	// Replay returns the same object and keeps one sealed source; the URL is never stored in clear text.
	if again := f.ingest(t, model.KindImage, "/photo", ""); again.ID != o.ID {
		t.Fatal("idempotency")
	}
	var sealed []byte
	if err := f.store.Pool.QueryRow(ctx, "SELECT url_ciphertext FROM media.remote_sources WHERE object_id=$1", o.ID).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("bot-secret-token")) || bytes.Contains(sealed, []byte("/photo")) {
		t.Fatal("remote URL stored in clear text")
	}
	if _, err := f.media.IngestRemote(ctx, IngestInput{TenantID: f.tenant, Kind: model.KindVideo, IdempotencyKey: "k:/photo", URL: f.remote.URL + "/photo"}); !errors.Is(err, ErrPrecondition) {
		t.Fatal("idempotency key reused for another kind", err)
	}
	if worked, _ := f.worker.ProcessOne(ctx, LargeKinds); worked {
		t.Fatal("the large lane must not take images")
	}
	f.process(t, ImageKinds)

	v := f.get(t, o.ID)
	if v.Object.Status != model.StatusReady || v.Object.ContentType != "image/png" || v.Object.Width != 2400 || v.Object.Height != 1200 || v.Object.SizeBytes != int64(len(f.pages["/photo"])) || len(v.Object.SHA256) != 64 {
		t.Fatal("ready object", v.Object)
	}
	if len(v.URLs) != 2 || v.URLs["full"] == "" || v.URLs["thumb"] == "" {
		t.Fatal("urls", v.URLs)
	}
	resp, body := download(t, v.URLs["thumb"])
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(body))
	if err != nil || cfg.Width != 320 || cfg.Height != 160 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatal("thumb", cfg, err)
	}
	if f.count(t, "SELECT count(*) FROM media.remote_sources WHERE object_id=$1", o.ID) != 0 {
		t.Fatal("remote source must be deleted after the download")
	}
	// Variant filter and TTL clamp.
	views, expires, err := f.media.Get(ctx, GetInput{TenantID: f.tenant, IDs: []string{strings.ToUpper(o.ID)}, Variants: []string{"thumb"}, TTL: 10 * time.Hour})
	if err != nil || len(views) != 1 || len(views[0].URLs) != 1 || time.Until(expires) > time.Hour+time.Minute {
		t.Fatal("filtered get", err)
	}
	// Another tenant sees nothing and cannot delete it.
	other, _, err := f.media.Get(ctx, GetInput{TenantID: uuid.NewString(), IDs: []string{o.ID}})
	if err != nil || len(other) != 0 {
		t.Fatal("tenant isolation", len(other), err)
	}
	if n, err := f.media.Delete(ctx, uuid.NewString(), []string{o.ID}); err != nil || n != 0 {
		t.Fatal("cross-tenant delete", n, err)
	}

	if n, err := f.media.Delete(ctx, f.tenant, []string{o.ID}); err != nil || n != 1 {
		t.Fatal("delete", n, err)
	}
	if v := f.get(t, o.ID); v.Object.Status != model.StatusDeleted || len(v.URLs) != 0 {
		t.Fatal("deleted object must have no URLs")
	}
	if n, failed, err := f.worker.Purge(ctx); err != nil || n != 1 || failed != 0 {
		t.Fatal("purge", n, failed, err)
	}
	if keys := f.stub.Keys(); len(keys) != 0 {
		t.Fatal("R2 keys left after purge", keys)
	}
	if f.count(t, "SELECT count(*) FROM media.objects WHERE id=$1 AND purged_at IS NOT NULL", o.ID) != 1 {
		t.Fatal("purge not recorded")
	}
	if n, _, _ := f.worker.Purge(ctx); n != 0 {
		t.Fatal("a purged object is purged again")
	}
}

func TestAvatarVariantsAndNoExpiry(t *testing.T) {
	f := newFixture(t)
	f.pages["/avatar"] = pngBytes(t, 160, 160)
	o := f.ingest(t, model.KindAvatar, "/avatar", "")
	if o.ExpiresAt != nil {
		t.Fatal("avatars do not expire")
	}
	f.process(t, ImageKinds)
	v := f.get(t, o.ID)
	if v.Object.Status != model.StatusReady || len(v.URLs) != 3 || v.URLs["small"] == "" {
		t.Fatal("avatar variants", v.URLs)
	}
	_, body := download(t, v.URLs["small"])
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(body)); err != nil || cfg.Width != 64 {
		t.Fatal("small avatar", err)
	}
}

func TestFileStoredAsIsAndServedAsAttachment(t *testing.T) {
	f := newFixture(t)
	f.pages["/doc"] = []byte("%PDF-1.4 fake document")
	o := f.ingest(t, model.KindFile, "/doc", "../Báo giá.pdf")
	if o.Filename != "Báo giá.pdf" {
		t.Fatal("sanitized filename", o.Filename)
	}
	f.process(t, LargeKinds)
	v := f.get(t, o.ID)
	if v.Object.ContentType != "application/pdf" || len(v.URLs) != 1 {
		t.Fatal("file", v.Object.ContentType, v.URLs)
	}
	resp, body := download(t, v.URLs["original"])
	if !bytes.Equal(body, f.pages["/doc"]) || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatal("file bytes or disposition", resp.Header.Get("Content-Disposition"))
	}
}

func sampleVideo(t *testing.T) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		// A minimal ISO BMFF header: enough for the sniffer, not for ffmpeg.
		return append([]byte("\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom"), make([]byte, 64)...)
	}
	path := filepath.Join(t.TempDir(), "v.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc=size=96x64:rate=10:duration=1", "-pix_fmt", "yuv420p", "-y", path).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	data, _ := os.ReadFile(path)
	return data
}

func TestVideoWithoutFFmpegIsReadyWithoutPoster(t *testing.T) {
	f := newFixture(t)
	f.pages["/clip"] = sampleVideo(t)
	o := f.ingest(t, model.KindVideo, "/clip", "")
	f.process(t, LargeKinds)
	v := f.get(t, o.ID)
	if v.Object.Status != model.StatusReady || v.Object.ErrorCode != "poster_unavailable" || len(v.URLs) != 1 || v.URLs["original"] == "" {
		t.Fatal("video without ffmpeg", v.Object.Status, v.Object.ErrorCode, v.URLs)
	}
	if _, body := download(t, v.URLs["original"]); !bytes.Equal(body, f.pages["/clip"]) {
		t.Fatal("original must be kept byte for byte")
	}
}

func TestVideoPosterWithFFmpeg(t *testing.T) {
	tool := video.New("ffprobe", "ffmpeg")
	if !tool.Available() {
		t.Skip("ffmpeg not installed")
	}
	f := newFixture(t)
	f.worker.Video = tool
	f.pages["/clip"] = sampleVideo(t)
	o := f.ingest(t, model.KindVideo, "/clip", "")
	f.process(t, LargeKinds)
	v := f.get(t, o.ID)
	if v.Object.Status != model.StatusReady || v.Object.ErrorCode != "" || v.Object.Width != 96 || v.Object.Height != 64 || v.Object.DurationMS < 900 || v.URLs["poster"] == "" {
		t.Fatal("video with poster", v.Object, v.URLs)
	}
}

func TestFailuresRetriesAndCaps(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	// Wrong content for the kind fails permanently on the first attempt and drops the sealed URL.
	f.pages["/notimage"] = []byte("<html>not an image</html>")
	bad := f.ingest(t, model.KindImage, "/notimage", "")
	f.process(t, ImageKinds)
	if v := f.get(t, bad.ID); v.Object.Status != model.StatusFailed || v.Object.ErrorCode != "unsupported_type" {
		t.Fatal("unsupported type", v.Object.Status, v.Object.ErrorCode)
	}
	if f.count(t, "SELECT count(*) FROM media.remote_sources WHERE object_id=$1", bad.ID) != 0 {
		t.Fatal("failed object keeps its URL")
	}
	// Over the kind's limit.
	f.pages["/huge"] = bytes.Repeat([]byte{0xFF, 0xD8, 0xFF, 0}, (10<<20)/4+1)
	huge := f.ingest(t, model.KindImage, "/huge", "")
	f.process(t, ImageKinds)
	if v := f.get(t, huge.ID); v.Object.Status != model.StatusFailed || v.Object.ErrorCode != "too_large" {
		t.Fatal("size cap", v.Object.ErrorCode)
	}
	// A transient remote error is retried later with backoff.
	f.status["/busy"] = http.StatusServiceUnavailable
	busy := f.ingest(t, model.KindImage, "/busy", "")
	f.process(t, ImageKinds)
	if v := f.get(t, busy.ID); v.Object.Status != model.StatusPending || v.Object.ErrorCode != "http_status" {
		t.Fatal("retry", v.Object.Status)
	}
	if f.count(t, "SELECT count(*) FROM media.objects WHERE id=$1 AND attempts=1 AND available_at>now()+interval '10 seconds'", busy.ID) != 1 {
		t.Fatal("backoff")
	}
	if worked, _ := f.worker.ProcessOne(ctx, ImageKinds); worked {
		t.Fatal("job retried before its backoff")
	}
	// The sixth failed attempt is final.
	f.store.Pool.Exec(ctx, "UPDATE media.objects SET attempts=5,available_at=now() WHERE id=$1", busy.ID)
	f.process(t, ImageKinds)
	if v := f.get(t, busy.ID); v.Object.Status != model.StatusFailed {
		t.Fatal("attempts exhausted", v.Object.Status)
	}
}

func TestLeaseFencing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.pages["/p"] = pngBytes(t, 10, 10)
	o := f.ingest(t, model.KindImage, "/p", "")
	first, err := f.store.Claim(ctx, ImageKinds, Lease)
	if err != nil || first.ID != o.ID || first.SourceCiphertext == nil {
		t.Fatal("claim", err)
	}
	if _, err := f.store.Claim(ctx, ImageKinds, Lease); err == nil {
		t.Fatal("a leased job was claimed twice")
	}
	// The lease expires; another worker takes over with a new fence.
	f.store.Pool.Exec(ctx, "UPDATE media.objects SET lease_until=now()-interval '1 second' WHERE id=$1", o.ID)
	second, err := f.store.Claim(ctx, ImageKinds, Lease)
	if err != nil || second.Fence != first.Fence+1 || second.Attempts != 2 {
		t.Fatal("takeover", err)
	}
	if err := f.store.Finish(ctx, first, repository.Result{ContentType: "image/png", SizeBytes: 1}); !errors.Is(err, repository.ErrLeaseLost) {
		t.Fatal("stale fence finished the job", err)
	}
	if _, err := f.store.Fail(ctx, first, "x", true); !errors.Is(err, repository.ErrLeaseLost) {
		t.Fatal("stale fence failed the job", err)
	}
	// Deleting an object in flight makes the worker lose its lease.
	if _, err := f.media.Delete(ctx, f.tenant, []string{o.ID}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Finish(ctx, second, repository.Result{ContentType: "image/png", SizeBytes: 1}); !errors.Is(err, repository.ErrLeaseLost) {
		t.Fatal("deleted object finished", err)
	}
	// A lease that expires on the last attempt fails the object.
	f.pages["/q"] = pngBytes(t, 10, 10)
	q := f.ingest(t, model.KindImage, "/q", "")
	f.store.Pool.Exec(ctx, "UPDATE media.objects SET status='processing',attempts=6,lease_until=now()-interval '1 second' WHERE id=$1", q.ID)
	if worked, _ := f.worker.ProcessOne(ctx, ImageKinds); worked {
		t.Fatal("exhausted job claimed")
	}
	if v := f.get(t, q.ID); v.Object.Status != model.StatusFailed || v.Object.ErrorCode != "attempts_exhausted" {
		t.Fatal("exhausted lease", v.Object.Status)
	}
}

func TestRetentionSweep(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	now := time.Now()
	mk := func(path string, kind model.Kind) string {
		f.pages[path] = pngBytes(t, 4, 4)
		return f.ingest(t, kind, path, "").ID
	}
	expired, live, stalePending, oldFailed, avatar := mk("/a", model.KindImage), mk("/b", model.KindImage), mk("/c", model.KindImage), mk("/d", model.KindImage), mk("/e", model.KindAvatar)
	f.store.Pool.Exec(ctx, "UPDATE media.objects SET status='ready',expires_at=now()-interval '1 minute' WHERE id=$1", expired)
	f.store.Pool.Exec(ctx, "UPDATE media.objects SET status='ready' WHERE id=$1", live)
	f.store.Pool.Exec(ctx, "UPDATE media.objects SET created_at=now()-interval '25 hours' WHERE id=$1", stalePending)
	f.store.Pool.Exec(ctx, "UPDATE media.objects SET status='failed',updated_at=now()-interval '8 days' WHERE id=$1", oldFailed)
	f.store.Pool.Exec(ctx, "UPDATE media.objects SET status='ready',created_at=now()-interval '1000 days' WHERE id=$1", avatar)
	n, err := f.worker.Sweep(ctx, now)
	if err != nil || n != 3 {
		t.Fatal("sweep", n, err)
	}
	want := map[string]model.Status{expired: model.StatusDeleted, stalePending: model.StatusDeleted, oldFailed: model.StatusDeleted, live: model.StatusReady, avatar: model.StatusReady}
	for id, status := range want {
		if got := f.get(t, id).Object.Status; got != status {
			t.Errorf("%s: %s, want %s", id, got, status)
		}
	}
	if f.count(t, "SELECT count(*) FROM media.remote_sources WHERE object_id=$1", stalePending) != 0 {
		t.Fatal("swept pending object keeps its URL")
	}
}

func TestPinnedMediaSurvivesRetention(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.pages["/a"] = pngBytes(t, 4, 4)
	id := f.ingest(t, model.KindImage, "/a", "").ID
	if n, err := f.media.SetPinned(ctx, uuid.NewString(), []string{id}, true); err != nil || n != 0 {
		t.Fatal("another tenant", n, err)
	}
	if n, err := f.media.SetPinned(ctx, f.tenant, []string{id}, true); err != nil || n != 1 {
		t.Fatal("pin", n, err)
	}
	f.store.Pool.Exec(ctx, "UPDATE media.objects SET status='ready',expires_at=now()-interval '1 minute' WHERE id=$1", id)
	if n, err := f.worker.Sweep(ctx, time.Now()); err != nil || n != 0 || f.get(t, id).Object.Status != model.StatusReady {
		t.Fatal("pinned object swept", n, err)
	}
	if _, err := f.media.SetPinned(ctx, f.tenant, []string{id}, false); err != nil {
		t.Fatal(err)
	}
	if n, err := f.worker.Sweep(ctx, time.Now()); err != nil || n != 1 {
		t.Fatal("released object kept", n, err)
	}
	// A deleted object cannot be pinned again.
	if n, err := f.media.SetPinned(ctx, f.tenant, []string{id}, true); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestUploadFlowAndDeleteTenant(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	data := pngBytes(t, 50, 40)
	up, err := f.media.CreateUpload(ctx, UploadInput{TenantID: f.tenant, Kind: model.KindImage, IdempotencyKey: "upload-1", ContentType: "image/png", SizeBytes: int64(len(data))})
	if err != nil || up.PutURL == "" || up.Headers["Content-Type"] != "image/png" {
		t.Fatal("create upload", err)
	}
	if worked, _ := f.worker.ProcessOne(ctx, ImageKinds); worked {
		t.Fatal("an upload must wait for CompleteUpload")
	}
	if _, err := f.media.CompleteUpload(ctx, f.tenant, up.Object.ID); !errors.Is(err, ErrPrecondition) {
		t.Fatal("complete before the PUT", err)
	}
	if _, err := f.media.CompleteUpload(ctx, uuid.NewString(), up.Object.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("other tenant", err)
	}
	req, _ := http.NewRequest(http.MethodPut, up.PutURL, bytes.NewReader(data))
	req.Header.Set("Content-Type", "image/png")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatal("put", err)
	}
	resp.Body.Close()
	if _, err := f.media.CompleteUpload(ctx, f.tenant, up.Object.ID); err != nil {
		t.Fatal(err)
	}
	f.process(t, ImageKinds)
	v := f.get(t, up.Object.ID)
	if v.Object.Status != model.StatusReady || v.Object.Width != 50 || len(v.URLs) != 2 {
		t.Fatal("processed upload", v.Object.Status, v.URLs)
	}
	for _, k := range f.stub.Keys() {
		if strings.HasSuffix(k, ".upload") {
			t.Fatal("staging key kept", k)
		}
	}
	if again, err := f.media.CompleteUpload(ctx, f.tenant, up.Object.ID); err != nil || again.Status != model.StatusReady {
		t.Fatal("complete is idempotent", err)
	}

	f.pages["/x"] = pngBytes(t, 4, 4)
	f.ingest(t, model.KindImage, "/x", "")
	n, err := f.media.DeleteTenant(ctx, f.tenant)
	if err != nil || n != 2 {
		t.Fatal("delete tenant", n, err)
	}
	if _, _, err := f.worker.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if keys := f.stub.Keys(); len(keys) != 0 {
		t.Fatal("tenant keys left", keys)
	}
}

// A worker that uploaded variants and then crashed before Finish leaves keys and a processing row. The lease
// expires on the last attempt, the object fails, and the purge removes the keys.
func TestCrashBetweenUploadAndFinishIsCleanedUp(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.pages["/p"] = pngBytes(t, 40, 40)
	o := f.ingest(t, model.KindImage, "/p", "")
	job, err := f.store.Claim(ctx, ImageKinds, Lease)
	if err != nil {
		t.Fatal(err)
	}
	// The crashed worker's uploads.
	if _, err := f.worker.process(ctx, job); err != nil {
		t.Fatal(err)
	}
	if len(f.stub.Keys()) != 2 {
		t.Fatal("variants not uploaded", f.stub.Keys())
	}
	f.store.Pool.Exec(ctx, "UPDATE media.objects SET attempts=$2,lease_until=now()-interval '1 second' WHERE id=$1", o.ID, model.MaxAttempts)
	if worked, _ := f.worker.ProcessOne(ctx, ImageKinds); worked {
		t.Fatal("an exhausted job must not be claimed")
	}
	if v := f.get(t, o.ID); v.Object.Status != model.StatusFailed || v.Object.ErrorCode != "attempts_exhausted" {
		t.Fatal("exhausted", v.Object.Status)
	}
	if n, failed, err := f.worker.Purge(ctx); err != nil || n != 1 || failed != 0 {
		t.Fatal("purge", n, failed, err)
	}
	if keys := f.stub.Keys(); len(keys) != 0 {
		t.Fatal("keys left after an exhausted job", keys)
	}
}

// Keys uploaded before a final failure are purged; a failed purge is retried, not forgotten.
func TestFailedJobKeysArePurgedWithRetry(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.pages["/clip"] = []byte("not a video at all")
	o := f.ingest(t, model.KindVideo, "/clip", "")
	prefix := model.Prefix(f.tenant, o.ID, o.CreatedAt)
	f.stub.PutObject(prefix+"original.mp4", []byte("partial"), "video/mp4") // left by an earlier attempt
	f.process(t, LargeKinds)
	if v := f.get(t, o.ID); v.Object.Status != model.StatusFailed {
		t.Fatal("failed", v.Object.Status)
	}
	f.stub.FailDeletes(true)
	if n, failed, err := f.worker.Purge(ctx); err != nil || n != 0 || failed != 1 {
		t.Fatal("a storage error must defer the purge", n, failed, err)
	}
	if f.count(t, "SELECT count(*) FROM media.objects WHERE id=$1 AND purged_at IS NULL", o.ID) != 1 {
		t.Fatal("a failed purge must stay queued")
	}
	f.stub.FailDeletes(false)
	if n, _, err := f.worker.Purge(ctx); err != nil || n != 1 || len(f.stub.Keys()) != 0 {
		t.Fatal("retried purge", n, err, f.stub.Keys())
	}
	// A stale worker that loses its lease on a failed object queues another purge.
	f.stub.PutObject(prefix+"thumb.jpg", []byte("late"), "image/jpeg")
	f.worker.afterLeaseLost(ctx, repository.Job{ID: o.ID, TenantID: f.tenant, CreatedAt: o.CreatedAt})
	if n, _, _ := f.worker.Purge(ctx); n != 1 || len(f.stub.Keys()) != 0 {
		t.Fatal("repurge after lease loss", n, f.stub.Keys())
	}
}

func TestConcurrentIngestWithSameKeyCreatesOneObject(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	const callers = 16
	ids := make(chan string, callers)
	errs := make(chan error, callers)
	start := make(chan struct{})
	for i := 0; i < callers; i++ {
		go func() {
			<-start
			o, err := f.media.IngestRemote(ctx, IngestInput{TenantID: f.tenant, Kind: model.KindImage, IdempotencyKey: "same-key", URL: f.remote.URL + "/p"})
			if err != nil {
				errs <- err
				return
			}
			ids <- o.ID
		}()
	}
	close(start)
	first := ""
	for i := 0; i < callers; i++ {
		select {
		case err := <-errs:
			t.Fatal(err)
		case id := <-ids:
			if first == "" {
				first = id
			} else if id != first {
				t.Fatal("different objects for one idempotency key")
			}
		}
	}
	if f.count(t, "SELECT count(*) FROM media.objects WHERE tenant_id=$1", f.tenant) != 1 ||
		f.count(t, "SELECT count(*) FROM media.remote_sources s JOIN media.objects o ON o.id=s.object_id WHERE o.tenant_id=$1", f.tenant) != 1 {
		t.Fatal("one object and one sealed source expected")
	}
}

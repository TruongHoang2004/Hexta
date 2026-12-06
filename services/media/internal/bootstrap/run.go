// Package bootstrap reads configuration and runs the media gRPC server, health endpoint and worker in one process.
package bootstrap

import (
	"context"
	"crypto/x509"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/services/media/internal/fetch"
	"github.com/TruongHoang2004/Hexta/services/media/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/media/internal/secret"
	"github.com/TruongHoang2004/Hexta/services/media/internal/service"
	"github.com/TruongHoang2004/Hexta/services/media/internal/storage"
	"github.com/TruongHoang2004/Hexta/services/media/internal/transport"
	"github.com/TruongHoang2004/Hexta/services/media/internal/video"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultGRPCAddr   = "127.0.0.1:50052"
	defaultHealthAddr = "127.0.0.1:8092"
	defaultRetention  = 180
	// minTokenLength is the minimum length of the shared service tokens (MEDIA_INTERNAL_TOKEN, MEDIA_URL_KEY).
	minTokenLength = 24
)

// Config is the media configuration read from the environment. Secrets may come from NAME or NAME_FILE.
type Config struct {
	DatabaseURL   string
	InternalToken string
	URLKey        string
	Storage       storage.Config
	RetentionDays int
	GRPCAddr      string
	HealthAddr    string
	FFprobe       string
	FFmpeg        string
	TempDir       string
	// FetchLocal and FetchCAFile let a local or test stack download from a provider mock (MEDIA_FETCH_LOCAL_HOSTS,
	// MEDIA_FETCH_CA_FILE). They are refused unless MEDIA_ENV is local or test.
	FetchLocal  []string
	FetchCAFile string
}

// LoadConfig validates the environment. Errors name the missing setting, never a value.
func LoadConfig(getenv func(string) string, readFile func(string) ([]byte, error)) (Config, error) {
	c := Config{DatabaseURL: getenv("MEDIA_DATABASE_URL"), GRPCAddr: getenv("MEDIA_GRPC_ADDR"), HealthAddr: getenv("MEDIA_HEALTH_ADDR"),
		FFprobe: getenv("MEDIA_FFPROBE_PATH"), FFmpeg: getenv("MEDIA_FFMPEG_PATH"), TempDir: getenv("MEDIA_TEMP_DIR"), RetentionDays: defaultRetention}
	if c.DatabaseURL == "" {
		return c, errors.New("missing MEDIA_DATABASE_URL")
	}
	token, err := LoadSecret(getenv, readFile, "MEDIA_INTERNAL_TOKEN")
	if err != nil {
		return c, err
	}
	if len(token) < minTokenLength {
		return c, errors.New("invalid secret MEDIA_INTERNAL_TOKEN: shorter than 24 characters")
	}
	key, err := LoadSecret(getenv, readFile, "MEDIA_URL_KEY")
	if err != nil {
		return c, err
	}
	c.InternalToken, c.URLKey = string(token), string(key)
	for _, name := range []string{"R2_ACCESS_KEY_ID", "R2_BUCKET"} {
		if strings.TrimSpace(getenv(name)) == "" {
			return c, errors.New("missing " + name)
		}
	}
	secretKey, err := LoadSecret(getenv, readFile, "R2_SECRET_ACCESS_KEY")
	if err != nil {
		return c, err
	}
	c.Storage = storage.Config{Endpoint: strings.TrimSpace(getenv("MEDIA_S3_ENDPOINT")), AccessKey: strings.TrimSpace(getenv("R2_ACCESS_KEY_ID")), SecretKey: string(secretKey), Bucket: strings.TrimSpace(getenv("R2_BUCKET"))}
	if c.Storage.Endpoint == "" {
		account := strings.TrimSpace(getenv("R2_ACCOUNT_ID"))
		if account == "" || strings.ContainsAny(account, "/.:@") {
			return c, errors.New("missing R2_ACCOUNT_ID (or MEDIA_S3_ENDPOINT)")
		}
		c.Storage.Endpoint = storage.R2Endpoint(account)
	}
	if v := strings.TrimSpace(getenv("MEDIA_RETENTION_DAYS")); v != "" {
		days, err := strconv.Atoi(v)
		if err != nil || days < 1 || days > 3650 {
			return c, errors.New("invalid MEDIA_RETENTION_DAYS (1-3650)")
		}
		c.RetentionDays = days
	}
	if c.GRPCAddr == "" {
		c.GRPCAddr = defaultGRPCAddr
	}
	if c.HealthAddr == "" {
		c.HealthAddr = defaultHealthAddr
	}
	if c.FFprobe == "" {
		c.FFprobe = "ffprobe"
	}
	if c.FFmpeg == "" {
		c.FFmpeg = "ffmpeg"
	}
	for _, h := range strings.Split(getenv("MEDIA_FETCH_LOCAL_HOSTS"), ",") {
		if h = strings.TrimSpace(h); h != "" {
			if strings.ContainsAny(h, "*/:@ ") {
				return c, errors.New("invalid MEDIA_FETCH_LOCAL_HOSTS: exact host names only")
			}
			c.FetchLocal = append(c.FetchLocal, h)
		}
	}
	c.FetchCAFile = strings.TrimSpace(getenv("MEDIA_FETCH_CA_FILE"))
	if env := strings.TrimSpace(getenv("MEDIA_ENV")); (len(c.FetchLocal) > 0 || c.FetchCAFile != "") && env != "local" && env != "test" {
		return c, errors.New("MEDIA_FETCH_LOCAL_HOSTS and MEDIA_FETCH_CA_FILE require MEDIA_ENV=local or test")
	}
	return c, nil
}

// fetcher builds the download client: the hardened production transport, or, with local hosts configured, one
// that can also reach the local provider mock and trusts its certificate.
func fetcher(cfg Config, policy fetch.Policy, readFile func(string) ([]byte, error)) (*fetch.Fetcher, error) {
	if len(policy.Local) == 0 {
		return fetch.New(policy), nil
	}
	var roots *x509.CertPool
	if cfg.FetchCAFile != "" {
		pem, err := readFile(cfg.FetchCAFile)
		if err != nil {
			return nil, errors.New("MEDIA_FETCH_CA_FILE unreadable")
		}
		if roots, err = x509.SystemCertPool(); err != nil || roots == nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("MEDIA_FETCH_CA_FILE holds no certificate")
		}
	}
	return fetch.NewWithTransport(policy, fetch.LocalTransport(policy, roots)), nil
}

func Run(ctx context.Context) error {
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	cfg, err := LoadConfig(os.Getenv, os.ReadFile)
	if err != nil {
		log.Error("media configuration invalid", "reason", err.Error())
		return err
	}
	sealer, err := secret.NewSealer(cfg.URLKey, 1)
	if err != nil {
		log.Error("media configuration invalid", "reason", "MEDIA_URL_KEY must be 64 hex characters")
		return err
	}
	objects, err := storage.New(cfg.Storage)
	if err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return errors.New("database unavailable")
	}
	defer pool.Close()
	if pool.Ping(ctx) != nil {
		log.Error("media database unavailable")
		return errors.New("database unavailable")
	}
	store := &repository.Store{Pool: pool}
	policy := fetch.DefaultPolicy()
	policy.Local = cfg.FetchLocal
	if len(policy.Local) > 0 {
		log.Warn("media fetch allows local provider hosts", "hosts", strings.Join(policy.Local, ","))
	}
	downloads, err := fetcher(cfg, policy, os.ReadFile)
	if err != nil {
		log.Error("media configuration invalid", "reason", err.Error())
		return err
	}
	media := &service.Media{Store: store, Objects: objects, Sealer: sealer, Policy: policy, RetentionDays: cfg.RetentionDays}
	tool := video.New(cfg.FFprobe, cfg.FFmpeg)
	if !tool.Available() {
		log.Warn("ffmpeg unavailable: videos are kept without poster")
	}
	worker := &service.Worker{Store: store, Objects: objects, Sealer: sealer, Fetcher: downloads, Video: tool, TempDir: cfg.TempDir, Log: log}

	listener, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		return err
	}
	grpcServer := transport.NewServer(cfg.InternalToken, media)
	health := &http.Server{Addr: cfg.HealthAddr, Handler: transport.Health(pool.Ping), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}

	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{}, 3)
	go func() { defer func() { done <- struct{}{} }(); worker.RunLane(workerCtx, service.ImageKinds, 2) }()
	go func() { defer func() { done <- struct{}{} }(); worker.RunLane(workerCtx, service.LargeKinds, 1) }()
	go func() { defer func() { done <- struct{}{} }(); worker.RunMaintenance(workerCtx) }()

	errch := make(chan error, 2)
	go func() { errch <- grpcServer.Serve(listener) }()
	go func() { errch <- health.ListenAndServe() }()
	log.Info("media started", "grpc", cfg.GRPCAddr, "health", cfg.HealthAddr, "retention_days", cfg.RetentionDays)
	select {
	case <-ctx.Done():
	case err = <-errch:
	}
	cancel()
	stopped := make(chan struct{})
	go func() { grpcServer.GracefulStop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		grpcServer.Stop()
	}
	shutdown, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	_ = health.Shutdown(shutdown)
	for i := 0; i < 3; i++ {
		<-done
	}
	if err == nil || errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Healthcheck probes the local health endpoint; the container healthcheck runs "media healthcheck" because the
// runtime image has no curl or wget.
func Healthcheck(ctx context.Context) error {
	addr := os.Getenv("MEDIA_HEALTH_ADDR")
	if addr == "" {
		addr = defaultHealthAddr
	}
	if host, port, err := net.SplitHostPort(addr); err == nil && (host == "" || host == "0.0.0.0" || host == "::") {
		addr = net.JoinHostPort("127.0.0.1", port)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/healthz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New("unhealthy")
	}
	return nil
}

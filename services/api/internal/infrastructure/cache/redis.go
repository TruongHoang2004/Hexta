package cache

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/tlsclient"
	"github.com/TruongHoang2004/Hexta/services/api/common/log"
	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/redis/go-redis/v9"
)

// Environment variables read by RedisSettingsFromEnv; prod/api.yaml expands the same names into redis.*.
const (
	EnvRedisAddr      = "REDIS_ADDR"
	EnvRedisPassword  = "REDIS_PASSWORD"
	EnvRedisTLS       = "REDIS_TLS"
	EnvRedisTLSCAFile = "REDIS_TLS_CA_FILE"
)

// RedisSettings connect one Redis client. An empty Password and TLS false connect in plaintext without AUTH.
type RedisSettings struct {
	Addr     string
	Password string
	TLS      bool
	// TLSCAFile is an optional PEM file of additional trusted CA certificates; it requires TLS.
	TLSCAFile string
}

// RedisSettingsFromEnv reads REDIS_ADDR, REDIS_PASSWORD, REDIS_TLS and REDIS_TLS_CA_FILE, for processes that dial
// Redis from the environment instead of the redis.* configuration. REDIS_TLS accepts the strconv.ParseBool values;
// empty means false.
func RedisSettingsFromEnv(getenv func(string) string) (RedisSettings, error) {
	useTLS := false
	if value := strings.TrimSpace(getenv(EnvRedisTLS)); value != "" {
		parsed, err := strconv.ParseBool(value)
		if err != nil {
			return RedisSettings{}, errors.New(EnvRedisTLS + " must be true or false")
		}
		useTLS = parsed
	}
	return RedisSettings{Addr: getenv(EnvRedisAddr), Password: getenv(EnvRedisPassword), TLS: useTLS, TLSCAFile: getenv(EnvRedisTLSCAFile)}, nil
}

// RedisSettingsFromConfig returns the redis.* settings of the API configuration.
func RedisSettingsFromConfig(cfg *config.Config) RedisSettings {
	return RedisSettings{Addr: cfg.Redis.Addr, Password: cfg.Redis.Password, TLS: cfg.Redis.TLS, TLSCAFile: cfg.Redis.TLSCAFile}
}

// Options builds go-redis options on DB 0. Errors name the setting, never the password.
func (s RedisSettings) Options(poolSize int) (*redis.Options, error) {
	caFile := strings.TrimSpace(s.TLSCAFile)
	if caFile != "" && !s.TLS {
		return nil, errors.New("redis TLS CA file needs TLS enabled")
	}
	options := &redis.Options{Addr: s.Addr, Password: s.Password, DB: 0, PoolSize: poolSize}
	if s.TLS {
		tlsConfig, err := tlsclient.Config(caFile)
		if err != nil {
			return nil, errors.New("redis " + err.Error())
		}
		options.TLSConfig = tlsConfig
	}
	return options, nil
}

type RedisClient struct {
	Client *redis.Client
}

func NewRedisClient() (*RedisClient, error) {
	settings := RedisSettingsFromConfig(config.AppConfig)
	options, err := settings.Options(10)
	if err != nil {
		return nil, err
	}
	log.Info(context.Background(), "🔌 Connecting to Redis at %s (TLS: %t, AUTH: %t)", settings.Addr, settings.TLS, settings.Password != "")
	rdb := redis.NewClient(options)

	if err := rdb.Ping(context.Background()).Err(); err != nil {
		return nil, err
	}

	log.Info(context.Background(), "✅ Redis connected")
	return &RedisClient{Client: rdb}, nil
}

func (r *RedisClient) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return r.Client.Set(ctx, key, value, ttl).Err()
}

func (r *RedisClient) Get(ctx context.Context, key string) ([]byte, error) {
	return r.Client.Get(ctx, key).Bytes()
}

func (r *RedisClient) Delete(ctx context.Context, key string) error {
	return r.Client.Del(ctx, key).Err()
}

package cache

import (
	"context"
	"crypto/tls"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/redis/go-redis/v9"
)

const fixtureRedisPassword = "fixture-redis-password-private"

func redisEnv(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestRedisOptionsWithoutSecurityKeepPlaintextWithoutAuth(t *testing.T) {
	settings, err := RedisSettingsFromEnv(redisEnv(map[string]string{EnvRedisAddr: "redis:6379"}))
	if err != nil {
		t.Fatal(err)
	}
	options, err := settings.Options(4)
	if err != nil {
		t.Fatal(err)
	}
	if options.Addr != "redis:6379" || options.DB != 0 || options.PoolSize != 4 || options.Password != "" || options.Username != "" || options.TLSConfig != nil {
		t.Fatalf("unexpected options: addr %s db %d pool %d auth %t tls %t", options.Addr, options.DB, options.PoolSize, options.Password != "", options.TLSConfig != nil)
	}
}

func TestRedisOptionsApplyPasswordAndTLS(t *testing.T) {
	settings, err := RedisSettingsFromEnv(redisEnv(map[string]string{EnvRedisAddr: "10.0.0.5:6379", EnvRedisPassword: fixtureRedisPassword, EnvRedisTLS: "true"}))
	if err != nil {
		t.Fatal(err)
	}
	options, err := settings.Options(10)
	if err != nil {
		t.Fatal(err)
	}
	if options.Addr != "10.0.0.5:6379" || options.Password != fixtureRedisPassword || options.PoolSize != 10 {
		t.Fatal("password not applied")
	}
	if options.TLSConfig == nil || options.TLSConfig.MinVersion != tls.VersionTLS12 || options.TLSConfig.InsecureSkipVerify {
		t.Fatal("TLS must be applied and verified at TLS 1.2 or later")
	}
	passwordOnly, err := RedisSettings{Addr: "10.0.0.5:6379", Password: fixtureRedisPassword}.Options(4)
	if err != nil || passwordOnly.Password != fixtureRedisPassword || passwordOnly.TLSConfig != nil {
		t.Fatalf("password without TLS: %v", err)
	}
}

func TestRedisSettingsFromConfig(t *testing.T) {
	cfg := &config.Config{}
	cfg.Redis.Addr = "redis:6379"
	cfg.Redis.Password = fixtureRedisPassword
	cfg.Redis.TLS = true
	cfg.Redis.TLSCAFile = "/etc/hexta/redis-ca.pem"
	want := RedisSettings{Addr: "redis:6379", Password: fixtureRedisPassword, TLS: true, TLSCAFile: "/etc/hexta/redis-ca.pem"}
	if got := RedisSettingsFromConfig(cfg); got != want {
		t.Fatal("redis.* settings not carried over")
	}
}

func TestRedisSettingsRejectInvalidValues(t *testing.T) {
	notPEM := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(notPEM, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RedisSettingsFromEnv(redisEnv(map[string]string{EnvRedisTLS: "maybe", EnvRedisPassword: fixtureRedisPassword})); err == nil {
		t.Fatal("REDIS_TLS must be a boolean")
	}
	for name, settings := range map[string]RedisSettings{
		"CA file without TLS":         {Addr: "redis:6379", Password: fixtureRedisPassword, TLSCAFile: notPEM},
		"missing CA file":             {Addr: "redis:6379", Password: fixtureRedisPassword, TLS: true, TLSCAFile: filepath.Join(t.TempDir(), "absent.pem")},
		"CA file without certificate": {Addr: "redis:6379", Password: fixtureRedisPassword, TLS: true, TLSCAFile: notPEM},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := settings.Options(4)
			if err == nil {
				t.Fatal("expected invalid settings to be rejected")
			}
			if strings.Contains(err.Error(), fixtureRedisPassword) {
				t.Fatal("the error disclosed the password")
			}
		})
	}
}

// Opt-in check against a Redis that requires a password: API_TEST_REDIS_AUTH_ADDR and API_TEST_REDIS_AUTH_PASSWORD,
// plus API_TEST_REDIS_AUTH_TLS=true and API_TEST_REDIS_AUTH_TLS_CA_FILE for a TLS port.
func TestRedisSettingsAuthenticateLive(t *testing.T) {
	if os.Getenv("API_TEST_REDIS_AUTH_ADDR") == "" {
		t.Skip("API_TEST_REDIS_AUTH_ADDR is required for the Redis AUTH/TLS test")
	}
	settings, err := RedisSettingsFromEnv(func(name string) string {
		return os.Getenv("API_TEST_REDIS_AUTH_" + strings.TrimPrefix(name, "REDIS_"))
	})
	if err != nil {
		t.Fatal(err)
	}
	if settings.Password == "" {
		t.Fatal("API_TEST_REDIS_AUTH_PASSWORD is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	bus, err := NewRealtimeBusForSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	defer bus.Close()
	if err := bus.Publish(ctx, "tenant-auth", types.RealtimeHint{ThreadID: "thread-1", Reason: types.RealtimeConversationChanged}); err != nil {
		t.Fatalf("publish with the configured password failed: %v", err)
	}
	unauthenticated := settings
	unauthenticated.Password = ""
	options, err := unauthenticated.Options(1)
	if err != nil {
		t.Fatal(err)
	}
	client := redis.NewClient(options)
	defer client.Close()
	if err := client.Ping(ctx).Err(); err == nil {
		t.Fatal("the server accepted a client without the password; the test proves nothing")
	}
}

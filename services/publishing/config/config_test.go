package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/joho/godotenv"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
)

func TestValidateAuth(t *testing.T) {
	valid := func() *Config {
		cfg := &Config{}
		cfg.JWT.AccessTokenSecret = "fixture-access-signing-key-32-bytes-minimum"
		cfg.JWT.RefreshTokenSecret = "fixture-refresh-signing-key-32-bytes-minimum"
		return cfg
	}
	for _, production := range []bool{false, true} {
		t.Run(map[bool]string{false: "development", true: "production"}[production], func(t *testing.T) {
			for _, tc := range []struct {
				name   string
				mutate func(*Config)
			}{
				{"missing access", func(c *Config) { c.JWT.AccessTokenSecret = "" }},
				{"missing refresh", func(c *Config) { c.JWT.RefreshTokenSecret = "" }},
				{"short access", func(c *Config) { c.JWT.AccessTokenSecret = "short-private-fixture" }},
				{"short refresh", func(c *Config) { c.JWT.RefreshTokenSecret = "short-private-fixture" }},
				{"unexpanded variable", func(c *Config) { c.JWT.AccessTokenSecret = "${UNEXPANDED_PRIVATE_SIGNING_KEY_VARIABLE}" }},
				{"legacy fallback", func(c *Config) { c.JWT.AccessTokenSecret = "access-token-secret-fallback-for-dev" }},
				{"shared keys", func(c *Config) { c.JWT.RefreshTokenSecret = c.JWT.AccessTokenSecret }},
				{"whitespace", func(c *Config) { c.JWT.RefreshTokenSecret = " " + c.JWT.RefreshTokenSecret }},
			} {
				t.Run(tc.name, func(t *testing.T) {
					cfg := valid()
					cfg.Server.Production = production
					tc.mutate(cfg)
					err := cfg.ValidateAuth()
					if err == nil {
						t.Fatal("expected invalid signing configuration to be rejected")
					}
					for _, secret := range []string{cfg.JWT.AccessTokenSecret, cfg.JWT.RefreshTokenSecret} {
						if secret != "" && strings.Contains(err.Error(), secret) {
							t.Fatal("validation disclosed a signing credential")
						}
					}
				})
			}
			cfg := valid()
			cfg.Server.Production = production
			if err := cfg.ValidateAuth(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAIConfigParsing(t *testing.T) {
	yamlConfig := `
server:
  name: test_api
  port: 8080
ai:
  provider: gemini
  api_key: test-api-key
  model: gemini-2.0-flash
  base_url: https://generativelanguage.googleapis.com
  timeout: 30
  max_tokens: 4096
  temperature: 0.7
`

	v := viper.New()
	v.SetConfigType("yaml")
	err := v.ReadConfig(strings.NewReader(yamlConfig))
	assert.NoError(t, err)

	var cfg Config
	err = v.Unmarshal(&cfg)
	assert.NoError(t, err)

	assert.Equal(t, "gemini", cfg.AI.Provider)
	assert.Equal(t, "test-api-key", cfg.AI.ApiKey)
	assert.Equal(t, "gemini-2.0-flash", cfg.AI.Model)
	assert.Equal(t, "https://generativelanguage.googleapis.com", cfg.AI.BaseURL)
	assert.Equal(t, 30, cfg.AI.Timeout)
	assert.Equal(t, 4096, cfg.AI.MaxTokens)
	assert.Equal(t, 0.7, cfg.AI.Temperature)
}

func TestConfigFileParsing(t *testing.T) {
	_ = godotenv.Load("../.env", ".env")
	v := viper.New()
	v.SetConfigName("config")
	v.AddConfigPath(".")
	v.AddConfigPath("./config")
	v.SetConfigType("yml")

	err := v.ReadInConfig()
	assert.NoError(t, err)

	for _, key := range v.AllKeys() {
		if val, ok := v.Get(key).(string); ok {
			v.Set(key, os.ExpandEnv(val))
		}
	}

	var cfg Config
	err = v.Unmarshal(&cfg)
	assert.NoError(t, err)
}

// TestDeployedConfigsKeepEveryEnvironmentSetting guards the config files Compose mounts over config.yaml: a setting
// that config.yaml reads from the environment but a mounted file omits is silently empty in that deployment (the
// media client was unconfigured in production this way).
func TestDeployedConfigsKeepEveryEnvironmentSetting(t *testing.T) {
	envKeys := func(path string) map[string]bool {
		v := viper.New()
		v.SetConfigFile(path)
		if err := v.ReadInConfig(); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		keys := map[string]bool{}
		for _, k := range v.AllKeys() {
			if strings.Contains(v.GetString(k), "${") {
				keys[k] = true
			}
		}
		return keys
	}
	base := envKeys("config.yaml")
	// Legacy in-process AI settings that no command reads (the Python service owns provider keys).
	delete(base, "ai.api_key")
	delete(base, "ai.model")
	for _, mounted := range []string{"../../../infrastructure/local/api.yaml"} {
		v := viper.New()
		v.SetConfigFile(mounted)
		if err := v.ReadInConfig(); err != nil {
			t.Fatalf("%s: %v", mounted, err)
		}
		for key := range base {
			if !v.IsSet(key) {
				t.Errorf("%s omits %s, which config.yaml reads from the environment", mounted, key)
			}
		}
	}
}

// A worker process loads the shared configuration without the JWT signing keys an HTTP process must have.
func TestWorkerConfigDoesNotRequireSigningKeys(t *testing.T) {
	t.Chdir("..")
	t.Setenv("JWT_ACCESS_TOKEN_SECRET", "")
	t.Setenv("JWT_REFRESH_TOKEN_SECRET", "")
	t.Setenv("KAFKA_BROKERS", "broker-a:9092,broker-b:9092")
	previous := AppConfig
	t.Cleanup(func() { AppConfig = previous })
	AppConfig = nil
	if err := LoadConfig(); err == nil || AppConfig != nil {
		t.Fatal("an HTTP process must reject missing signing keys")
	}
	if err := LoadWorkerConfig(); err != nil {
		t.Fatal(err)
	}
	if AppConfig == nil || AppConfig.Kafka.Brokers != "broker-a:9092,broker-b:9092" {
		t.Fatal("worker configuration not loaded", AppConfig)
	}
}

// Redis and Kafka security come from ${VAR} placeholders (AutomaticEnv cannot override nested keys); unset keeps
// plaintext without authentication.
func TestRedisAndKafkaSecuritySettings(t *testing.T) {
	t.Chdir("..")
	previous := AppConfig
	t.Cleanup(func() { AppConfig = previous })
	keys := []string{"REDIS_PASSWORD", "REDIS_TLS", "REDIS_TLS_CA_FILE", "KAFKA_SASL_MECHANISM", "KAFKA_SASL_USERNAME", "KAFKA_SASL_PASSWORD", "KAFKA_TLS", "KAFKA_TLS_CA_FILE"}
	for _, key := range keys {
		t.Setenv(key, "")
	}
	// load() uses the global viper, whose Set overrides from an earlier load would hide new environment values.
	load := func() error {
		viper.Reset()
		return LoadWorkerConfig()
	}
	t.Cleanup(viper.Reset)
	if err := load(); err != nil {
		t.Fatal(err)
	}
	if r, k := AppConfig.Redis, AppConfig.Kafka; r.Password != "" || r.TLS || r.TLSCAFile != "" || k.SASLMechanism != "" || k.SASLUsername != "" || k.SASLPassword != "" || k.TLS || k.TLSCAFile != "" {
		t.Fatal("unset variables must leave Redis and Kafka security empty")
	}

	t.Setenv("REDIS_PASSWORD", "fixture-redis-password-private")
	t.Setenv("REDIS_TLS", "true")
	t.Setenv("REDIS_TLS_CA_FILE", "/etc/hexta/redis-ca.pem")
	t.Setenv("KAFKA_SASL_MECHANISM", "SCRAM-SHA-512")
	t.Setenv("KAFKA_SASL_USERNAME", "hexta")
	t.Setenv("KAFKA_SASL_PASSWORD", "fixture-kafka-password-private")
	t.Setenv("KAFKA_TLS", "true")
	t.Setenv("KAFKA_TLS_CA_FILE", "/etc/hexta/kafka-ca.pem")
	if err := load(); err != nil {
		t.Fatal(err)
	}
	r, k := AppConfig.Redis, AppConfig.Kafka
	if r.Password != "fixture-redis-password-private" || !r.TLS || r.TLSCAFile != "/etc/hexta/redis-ca.pem" {
		t.Fatal("redis security not loaded")
	}
	if k.SASLMechanism != "SCRAM-SHA-512" || k.SASLUsername != "hexta" || k.SASLPassword != "fixture-kafka-password-private" || !k.TLS || k.TLSCAFile != "/etc/hexta/kafka-ca.pem" {
		t.Fatal("kafka security not loaded")
	}

	t.Setenv("KAFKA_TLS", "maybe")
	if err := load(); err == nil {
		t.Fatal("a non-boolean KAFKA_TLS must fail configuration loading")
	}
}

// TEST_PLATFORM_ENABLED turns the test-only channel type on, also through a mounted config.yaml without the channels
// block (the cluster ConfigMap); unset keeps it off.
func TestTestPlatformFlag(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config", "config.yaml"), []byte("server:\n  port: \"8080\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	previous := AppConfig
	t.Cleanup(func() { AppConfig = previous })
	t.Cleanup(viper.Reset)
	for value, want := range map[string]bool{"": false, "false": false, "true": true} {
		t.Setenv("TEST_PLATFORM_ENABLED", value)
		viper.Reset()
		if err := LoadWorkerConfig(); err != nil || AppConfig.Channels.TestPlatformEnabled != want {
			t.Fatalf("TEST_PLATFORM_ENABLED=%q: %v %v", value, AppConfig.Channels.TestPlatformEnabled, err)
		}
	}
}

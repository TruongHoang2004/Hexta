package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/joho/godotenv"
	"github.com/spf13/viper"
)

type Config struct {
	Database struct {
		Url string `yaml:"url" mapstructure:"url"`
	} `yaml:"database" mapstructure:"database"`
	Server struct {
		Name        string `yaml:"name" mapstructure:"name"`
		Port        string `yaml:"port" mapstructure:"port"`
		Production  bool   `yaml:"production" mapstructure:"production"`
		Trace       bool   `yaml:"trace" mapstructure:"trace"`
		FrontendURL string `yaml:"frontend_url" mapstructure:"frontend_url"`
	} `yaml:"server" mapstructure:"server"`
	JWT struct {
		AccessTokenSecret  string `yaml:"access_token_secret" mapstructure:"access_token_secret"`
		AccessTokenExpire  int    `yaml:"access_token_expire" mapstructure:"access_token_expire"`
		RefreshTokenSecret string `yaml:"refresh_token_secret" mapstructure:"refresh_token_secret"`
		RefreshTokenExpire int    `yaml:"refresh_token_expire" mapstructure:"refresh_token_expire"`
	} `yaml:"jwt" mapstructure:"jwt"`
	// Redis connection. Password and TLS are optional; empty password and tls false connect in plaintext without AUTH.
	Redis struct {
		Addr     string `yaml:"addr" mapstructure:"addr"`
		Password string `yaml:"password" mapstructure:"password"`
		TLS      bool   `yaml:"tls" mapstructure:"tls"`
		// TLSCAFile is an optional PEM file of additional trusted CA certificates; it requires tls.
		TLSCAFile string `yaml:"tls_ca_file" mapstructure:"tls_ca_file"`
	} `yaml:"redis" mapstructure:"redis"`
	OAuth struct {
		Google struct {
			ClientID     string `yaml:"client_id" mapstructure:"client_id"`
			ClientSecret string `yaml:"client_secret" mapstructure:"client_secret"`
			RedirectURL  string `yaml:"redirect_url" mapstructure:"redirect_url"`
		} `yaml:"google" mapstructure:"google"`
	} `yaml:"oauth" mapstructure:"oauth"`
	AI struct {
		ConsultURL string `yaml:"consult_url" mapstructure:"consult_url"`
		// RunAddr is the internal AIService gRPC host:port used by the reply router; empty hands bot
		// conversations that no script answers to staff.
		RunAddr       string  `yaml:"run_addr" mapstructure:"run_addr"`
		InternalToken string  `yaml:"internal_token" mapstructure:"internal_token"`
		Provider      string  `yaml:"provider" mapstructure:"provider"`
		ApiKey        string  `yaml:"api_key" mapstructure:"api_key"`
		Model         string  `yaml:"model" mapstructure:"model"`
		BaseURL       string  `yaml:"base_url" mapstructure:"base_url"`
		Timeout       int     `yaml:"timeout" mapstructure:"timeout"`
		MaxTokens     int     `yaml:"max_tokens" mapstructure:"max_tokens"`
		Temperature   float64 `yaml:"temperature" mapstructure:"temperature"`
	} `yaml:"ai" mapstructure:"ai"`
	Kafka struct {
		// Brokers is a comma-separated list; empty disables the outbox relay and events stay pending.
		Brokers string `yaml:"brokers" mapstructure:"brokers"`
		// Optional SASL: empty, PLAIN, SCRAM-SHA-256 or SCRAM-SHA-512, with a username and password. Empty mechanism,
		// username and password with tls false connect in plaintext without authentication.
		SASLMechanism string `yaml:"sasl_mechanism" mapstructure:"sasl_mechanism"`
		SASLUsername  string `yaml:"sasl_username" mapstructure:"sasl_username"`
		SASLPassword  string `yaml:"sasl_password" mapstructure:"sasl_password"`
		TLS           bool   `yaml:"tls" mapstructure:"tls"`
		// TLSCAFile is an optional PEM file of additional trusted CA certificates; it requires tls.
		TLSCAFile string `yaml:"tls_ca_file" mapstructure:"tls_ca_file"`
	} `yaml:"kafka" mapstructure:"kafka"`
	// Connector is the private machine endpoint for channel credentials; empty URL disables channel management.
	Connector struct {
		URL             string `yaml:"url" mapstructure:"url"`
		ManagementToken string `yaml:"management_token" mapstructure:"management_token"`
	} `yaml:"connector" mapstructure:"connector"`
	// Messaging splits the conversation read side (this API) from the write side (cmd/messaging-command).
	Messaging struct {
		// CommandURL is where the API forwards conversation writes; empty makes those routes answer 503.
		CommandURL string `yaml:"command_url" mapstructure:"command_url"`
		// CommandPort is the listen port of the messaging command process.
		CommandPort string `yaml:"command_port" mapstructure:"command_port"`
		// BotTokenSecret signs the short-lived tokens a bot runtime uses to act as one bot agent of one tenant on the
		// bot action endpoints (agent conversation P8a). Empty disables those endpoints; otherwise at least 32 bytes,
		// and never one of the user JWT keys.
		BotTokenSecret string `yaml:"bot_token_secret" mapstructure:"bot_token_secret"`
		// RunCallbackAddress is the listen address (host:port) of the AI run completion callback gRPC server in the
		// messaging command process (P8b). Empty disables it: the reply router polls GetRun as before. The AI service
		// authenticates with ai.internal_token and is configured with AI_RUN_CALLBACK_ADDRESS pointing here.
		RunCallbackAddress string `yaml:"run_callback_address" mapstructure:"run_callback_address"`
		// AutoAnswerMinReviewed overrides how many staff-reviewed AI answers automatic AI answers need (5–1000);
		// empty keeps the default (30). A demo deployment lowers it; the accept rate bar is unchanged.
		AutoAnswerMinReviewed string `yaml:"auto_answer_min_reviewed" mapstructure:"auto_answer_min_reviewed"`
		// WriteListenAddress is the listen address (host:port) of the messaging write gRPC server in the messaging
		// command process, the only process that writes conversation tables. The ingress worker forwards consumed
		// inbound messages and delivery results to WriteAddress with WriteToken (at least 24 bytes). Empty
		// WriteListenAddress disables the server; an ingress worker without WriteAddress cannot apply events and
		// keeps retrying without committing offsets.
		WriteListenAddress string `yaml:"write_listen_address" mapstructure:"write_listen_address"`
		WriteAddress       string `yaml:"write_address" mapstructure:"write_address"`
		WriteToken         string `yaml:"write_token" mapstructure:"write_token"`
	} `yaml:"messaging" mapstructure:"messaging"`
	// Media is the internal media service (attachments and avatars); an empty address disables media reads, so
	// attachments read as unavailable and conversations show no avatar.
	Media struct {
		GRPCAddr      string `yaml:"grpc_addr" mapstructure:"grpc_addr"`
		InternalToken string `yaml:"internal_token" mapstructure:"internal_token"`
	} `yaml:"media" mapstructure:"media"`
	// WorkspaceDirectory is the core-platform read API the publishing service calls for workspace standing and
	// membership (DDD plan phase 3). An empty or unresolved token leaves the endpoints unregistered (fail closed).
	WorkspaceDirectory struct {
		InternalToken string `yaml:"internal_token" mapstructure:"internal_token"`
		// BaseURL is the core API the standalone publishing service asks for workspace standing and membership
		// (WORKSPACE_DIRECTORY_URL). Set, the publishing processes run on their own database (hexta_publishing);
		// empty, they run inside the monolith against the shared database.
		BaseURL string `yaml:"base_url" mapstructure:"base_url"`
	} `yaml:"workspace_directory" mapstructure:"workspace_directory"`
	// Channels holds channel type switches.
	Channels struct {
		// TestPlatformEnabled lists and accepts the "Test platform" channel type (TEST_PLATFORM_ENABLED, default off): a
		// bot platform at an owner-supplied URL that speaks the Telegram Bot API, for load tests from the local mock
		// platform. The connector needs the same flag to call such URLs.
		TestPlatformEnabled bool `yaml:"test_platform_enabled" mapstructure:"test_platform_enabled"`
	} `yaml:"channels" mapstructure:"channels"`
	Facebook struct {
		AppID        string `yaml:"app_id" mapstructure:"app_id"`
		GraphVersion string `yaml:"graph_version" mapstructure:"graph_version"`
		// DialogURL overrides the Meta OAuth dialog host, for isolated tests only.
		DialogURL string `yaml:"dialog_url" mapstructure:"dialog_url"`
		// PublishingEnabled (META_PUBLISHING_ENABLED, default off) requests posting permissions from Meta.
		PublishingEnabled bool `yaml:"publishing_enabled" mapstructure:"publishing_enabled"`
	} `yaml:"facebook" mapstructure:"facebook"`
}

var AppConfig *Config

// LoadConfig loads the configuration for a process that serves authenticated HTTP, so the JWT signing keys must be
// valid.
func LoadConfig() error {
	cfg, err := load()
	if err != nil {
		return err
	}
	if err := cfg.ValidateAuth(); err != nil {
		return err
	}
	AppConfig = cfg
	return nil
}

// LoadWorkerConfig loads the same configuration for a background worker that serves no HTTP and never issues or
// verifies tokens, so it does not require (and should not be given) the JWT signing keys.
func LoadWorkerConfig() error {
	cfg, err := load()
	if err != nil {
		return err
	}
	AppConfig = cfg
	return nil
}

func load() (*Config, error) {
	godotenv.Load()

	viper.SetConfigName("config")
	viper.AddConfigPath("./config")
	viper.SetConfigType("yml")

	viper.AutomaticEnv()
	// A mounted config.yaml that omits the channels block (the cluster ConfigMap) still honours the environment flag.
	viper.SetDefault("channels.test_platform_enabled", "${TEST_PLATFORM_ENABLED}")
	viper.SetDefault("facebook.publishing_enabled", "${META_PUBLISHING_ENABLED}")

	if err := viper.ReadInConfig(); err != nil {
		fmt.Println("Error reading config:", err)
		return nil, err
	}

	// Expand environment variables in config values
	for _, key := range viper.AllKeys() {
		if val, ok := viper.Get(key).(string); ok {
			viper.Set(key, os.ExpandEnv(val))
		}
	}

	cfg := &Config{}
	if err := viper.Unmarshal(cfg); err != nil {
		return nil, err
	}
	if value := strings.TrimSpace(cfg.Messaging.AutoAnswerMinReviewed); value != "" {
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || !types.SetAutoAnswerMinReviewed(n) {
			return nil, fmt.Errorf("messaging.auto_answer_min_reviewed must be an integer from %d to %d", types.AutoAnswerMinReviewedFloor, types.AutoAnswerMinReviewedCeiling)
		}
	}
	return cfg, nil
}

// ValidateAuth fails closed before an authentication service can issue tokens.
// Errors identify the invalid setting without including credential values.
func (c *Config) ValidateAuth() error {
	if c == nil {
		return fmt.Errorf("authentication configuration is required")
	}
	for _, key := range []struct{ name, value string }{
		{"jwt.access_token_secret", c.JWT.AccessTokenSecret},
		{"jwt.refresh_token_secret", c.JWT.RefreshTokenSecret},
	} {
		if len(key.value) < 32 || strings.TrimSpace(key.value) != key.value || strings.Contains(key.value, "${") || strings.Contains(key.value, "fallback-for-dev") {
			return fmt.Errorf("%s must be an explicitly configured signing key of at least 32 bytes", key.name)
		}
	}
	if c.JWT.AccessTokenSecret == c.JWT.RefreshTokenSecret {
		return fmt.Errorf("access and refresh signing keys must differ")
	}
	return nil
}

package bootstrap

import (
	"context"
	"strings"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const fixtureKafkaPassword = "fixture-kafka-password-private"

func TestKafkaSecurityFromConfig(t *testing.T) {
	cfg := &config.Config{}
	security, err := kafkaSecurity(cfg)
	if err != nil || security.Enabled() {
		t.Fatalf("empty kafka.* security must stay plaintext: %v %s", err, security)
	}
	cfg.Kafka.SASLMechanism = "SCRAM-SHA-512"
	cfg.Kafka.SASLUsername = "hexta"
	cfg.Kafka.SASLPassword = fixtureKafkaPassword
	cfg.Kafka.TLS = true
	security, err = kafkaSecurity(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if security.String() != "SASL SCRAM-SHA-512 over TLS" {
		t.Fatalf("kafka.* security not applied: %s", security)
	}
	cfg.Kafka.SASLMechanism = "GSSAPI"
	if _, err := kafkaSecurity(cfg); err == nil || strings.Contains(err.Error(), fixtureKafkaPassword) {
		t.Fatalf("an unknown mechanism must be rejected without the password: %v", err)
	}
}

// Invalid kafka.* security fails startup instead of relaying events in plaintext or never connecting.
func TestOutboxRelayRejectsInvalidKafkaSecurity(t *testing.T) {
	cfg := &config.Config{}
	cfg.Kafka.Brokers = "kafka:9094"
	cfg.Kafka.SASLMechanism = "SCRAM-SHA-512"
	cfg.Kafka.SASLPassword = fixtureKafkaPassword
	app := fx.New(BuildOutbox(), fx.Supply(&gorm.DB{}, cfg, zap.NewNop().Sugar()), fx.NopLogger)
	if app.Err() == nil {
		t.Fatal("outbox relay started with a SASL mechanism but no username")
	}
	if strings.Contains(app.Err().Error(), fixtureKafkaPassword) {
		t.Fatal("startup error disclosed the password")
	}
}

// The ingress consumers read Kafka and Redis security from the environment and refuse invalid values before
// touching the database.
func TestRunIngressRejectsInvalidSecuritySettings(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"kafka TLS":     {"KAFKA_TLS": "maybe"},
		"kafka SASL":    {"KAFKA_SASL_MECHANISM": "PLAIN", "KAFKA_SASL_PASSWORD": fixtureKafkaPassword},
		"redis TLS":     {"REDIS_ADDR": "redis:6379", "REDIS_TLS": "maybe"},
		"redis CA file": {"REDIS_ADDR": "redis:6379", "REDIS_TLS_CA_FILE": "/nonexistent/ca.pem"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, key := range []string{"KAFKA_SASL_MECHANISM", "KAFKA_SASL_USERNAME", "KAFKA_SASL_PASSWORD", "KAFKA_TLS", "KAFKA_TLS_CA_FILE",
				"REDIS_ADDR", "REDIS_PASSWORD", "REDIS_TLS", "REDIS_TLS_CA_FILE", "MEDIA_GRPC_ADDR"} {
				t.Setenv(key, env[key])
			}
			t.Setenv("KAFKA_BROKERS", "kafka:9094")
			err := RunIngress(context.Background(), nil)
			if err == nil {
				t.Fatal("ingress started with invalid security settings")
			}
			if strings.Contains(err.Error(), fixtureKafkaPassword) {
				t.Fatal("error disclosed the password")
			}
		})
	}
}

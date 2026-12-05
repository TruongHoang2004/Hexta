package bootstrap

import (
	"context"
	"strings"
	"testing"
)

// Invalid Kafka security fails startup before any secret is read or connection opened.
func TestRunRoleRejectsInvalidKafkaSecurity(t *testing.T) {
	t.Setenv("CONNECTOR_DATABASE_URL", "postgres://fixture")
	t.Setenv("KAFKA_BROKERS", "kafka:9094")
	t.Setenv("META_APP_ID", "facebook-disabled")
	t.Setenv("KAFKA_SASL_MECHANISM", "SCRAM-SHA-512")
	t.Setenv("KAFKA_SASL_USERNAME", "")
	t.Setenv("KAFKA_SASL_PASSWORD", "fixture-kafka-password-private")
	t.Setenv("KAFKA_TLS", "")
	t.Setenv("KAFKA_TLS_CA_FILE", "")
	err := RunRole(context.Background(), RoleHTTP)
	if err == nil || !strings.Contains(err.Error(), "kafka SASL") {
		t.Fatalf("expected the Kafka security error, got %v", err)
	}
	if strings.Contains(err.Error(), "fixture-kafka-password-private") {
		t.Fatal("error disclosed the password")
	}
}

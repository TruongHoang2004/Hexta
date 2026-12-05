package kafkatransport

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// Opt-in check against a broker listener that requires SASL (and optionally TLS): KAFKA_TEST_SECURE_BROKERS, an
// existing KAFKA_TEST_SECURE_TOPIC and KAFKA_TEST_SECURE_SASL_MECHANISM / _SASL_USERNAME / _SASL_PASSWORD / _TLS /
// _TLS_CA_FILE with the meaning of the KAFKA_* variables.
func TestSecurityPublishAndReadLive(t *testing.T) {
	brokers := os.Getenv("KAFKA_TEST_SECURE_BROKERS")
	topic := os.Getenv("KAFKA_TEST_SECURE_TOPIC")
	if brokers == "" || topic == "" {
		t.Skip("KAFKA_TEST_SECURE_BROKERS and KAFKA_TEST_SECURE_TOPIC are required for the Kafka SASL/TLS test")
	}
	security, err := SecurityFromEnv(func(name string) string {
		return os.Getenv("KAFKA_TEST_SECURE_" + strings.TrimPrefix(name, "KAFKA_"))
	})
	if err != nil {
		t.Fatal(err)
	}
	if !security.Enabled() {
		t.Fatal("configure SASL or TLS for this test")
	}
	addrs := strings.Split(brokers, ",")
	key := fmt.Sprintf("live-%d", time.Now().UnixNano())

	refused, cancelRefused := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelRefused()
	plain := NewTopicPublisher(addrs, topic)
	if err := plain.Publish(refused, key, []byte("must not be accepted")); err == nil {
		t.Fatal("the listener accepted a client without security; the test proves nothing")
	}
	_ = plain.Writer.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	publisher := NewTopicPublisher(addrs, topic, WithSecurity(security))
	defer publisher.Writer.Close()
	if err := publisher.Publish(ctx, key, []byte("secured")); err != nil {
		t.Fatalf("publish with %s failed: %v", security, err)
	}
	reader := NewTopicReader(addrs, key, topic, WithSecurity(security))
	defer reader.Close()
	for {
		m, err := reader.FetchMessage(ctx)
		if err != nil {
			t.Fatalf("read with %s failed: %v", security, err)
		}
		if string(m.Key) == key {
			if string(m.Value) != "secured" {
				t.Fatalf("unexpected value %q", m.Value)
			}
			return
		}
	}
}

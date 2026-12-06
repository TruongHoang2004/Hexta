package kafkatransport

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/segmentio/kafka-go"
)

const fixturePassword = "fixture-kafka-password-private"

func env(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func writeCA(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "hexta-test-kafka-ca"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUnsetSecurityKeepsPlaintextDefaults(t *testing.T) {
	security, err := SecurityFromEnv(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if security.Enabled() || security.String() != "no SASL in plaintext" {
		t.Fatalf("unset environment must mean plaintext, got %s", security)
	}
	for name, opts := range map[string][]Option{"no option": nil, "zero security": {WithSecurity(security)}, "nil option": {nil}} {
		t.Run(name, func(t *testing.T) {
			if w := NewTopicPublisher([]string{"broker:9092"}, "topic", opts...).Writer; w.Transport != nil {
				t.Fatal("publisher must keep kafka.DefaultTransport")
			}
			if w := NewMultiTopicPublisher([]string{"broker:9092"}, opts...).Writer; w.Transport != nil {
				t.Fatal("multi-topic publisher must keep kafka.DefaultTransport")
			}
			// A nil Dialer makes kafka.NewReader use kafka.DefaultDialer.
			if config := readerConfig([]string{"broker:9092"}, "group", "topic", opts); config.Dialer != nil {
				t.Fatal("reader must keep kafka.DefaultDialer")
			}
		})
	}
}

func TestSecurityAppliesSASLAndTLSToEveryConstructor(t *testing.T) {
	for _, tc := range []struct {
		name      string
		values    map[string]string
		mechanism string
		tls       bool
		describe  string
	}{
		{"scram-sha-512 over TLS", map[string]string{EnvSASLMechanism: "scram-sha-512", EnvSASLUsername: "hexta", EnvSASLPassword: fixturePassword, EnvTLS: "true"}, MechanismScramSHA512, true, "SASL SCRAM-SHA-512 over TLS"},
		{"scram-sha-256 plaintext", map[string]string{EnvSASLMechanism: " SCRAM-SHA-256 ", EnvSASLUsername: "hexta", EnvSASLPassword: fixturePassword}, MechanismScramSHA256, false, "SASL SCRAM-SHA-256 in plaintext"},
		{"plain over TLS", map[string]string{EnvSASLMechanism: "PLAIN", EnvSASLUsername: "hexta", EnvSASLPassword: fixturePassword, EnvTLS: "1"}, MechanismPlain, true, "SASL PLAIN over TLS"},
		{"TLS only", map[string]string{EnvTLS: "TRUE"}, "", true, "no SASL over TLS"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			security, err := SecurityFromEnv(env(tc.values))
			if err != nil {
				t.Fatal(err)
			}
			if !security.Enabled() || security.String() != tc.describe {
				t.Fatalf("got %s, want %s", security, tc.describe)
			}
			if strings.Contains(security.String(), fixturePassword) {
				t.Fatal("description disclosed the password")
			}
			check := func(what string, mechanism interface{ Name() string }, config *tls.Config) {
				t.Helper()
				switch {
				case tc.mechanism == "" && mechanism != nil:
					t.Fatalf("%s: unexpected SASL mechanism", what)
				case tc.mechanism != "" && (mechanism == nil || mechanism.Name() != tc.mechanism):
					t.Fatalf("%s: SASL mechanism not applied", what)
				case tc.tls != (config != nil):
					t.Fatalf("%s: TLS applied = %t, want %t", what, config != nil, tc.tls)
				case config != nil && (config.MinVersion != tls.VersionTLS12 || config.InsecureSkipVerify):
					t.Fatalf("%s: TLS must be verified at TLS 1.2 or later", what)
				}
			}
			opt := WithSecurity(security)
			for what, w := range map[string]*kafka.Writer{
				"publisher":             NewTopicPublisher([]string{"broker:9094"}, "topic", opt).Writer,
				"multi-topic publisher": NewMultiTopicPublisher([]string{"broker:9094"}, opt).Writer,
			} {
				transport, ok := w.Transport.(*kafka.Transport)
				if !ok {
					t.Fatalf("%s: no secured transport", what)
				}
				var mechanism interface{ Name() string }
				if transport.SASL != nil {
					mechanism = transport.SASL
				}
				check(what, mechanism, transport.TLS)
			}
			dialer := readerConfig([]string{"broker:9094"}, "group", "topic", []Option{opt}).Dialer
			if dialer == nil || dialer.Timeout != kafka.DefaultDialer.Timeout || !dialer.DualStack {
				t.Fatal("reader: secured dialer must keep the default dial settings")
			}
			var mechanism interface{ Name() string }
			if dialer.SASLMechanism != nil {
				mechanism = dialer.SASLMechanism
			}
			check("reader", mechanism, dialer.TLS)
		})
	}
}

func TestSecurityGivesEachConnectionPoolItsOwnTLSConfig(t *testing.T) {
	security, err := NewSecurity(Settings{TLS: true})
	if err != nil {
		t.Fatal(err)
	}
	a := NewTopicPublisher([]string{"broker:9094"}, "a", WithSecurity(security)).Writer.Transport.(*kafka.Transport).TLS
	b := NewTopicPublisher([]string{"broker:9094"}, "b", WithSecurity(security)).Writer.Transport.(*kafka.Transport).TLS
	if a == b {
		t.Fatal("publishers share one mutable TLS config")
	}
}

func TestSecurityTrustsTheCAFile(t *testing.T) {
	security, err := SecurityFromEnv(env(map[string]string{EnvTLS: "true", EnvTLSCAFile: writeCA(t)}))
	if err != nil {
		t.Fatal(err)
	}
	transport := NewTopicPublisher([]string{"broker:9094"}, "topic", WithSecurity(security)).Writer.Transport.(*kafka.Transport)
	if transport.TLS == nil || transport.TLS.RootCAs == nil {
		t.Fatal("the CA file was not applied")
	}
}

func TestSecurityRejectsInvalidSettings(t *testing.T) {
	notPEM := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(notPEM, []byte("not a certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		values map[string]string
	}{
		{"unknown mechanism", map[string]string{EnvSASLMechanism: "GSSAPI", EnvSASLUsername: "hexta", EnvSASLPassword: fixturePassword}},
		{"mechanism without username", map[string]string{EnvSASLMechanism: "SCRAM-SHA-512", EnvSASLPassword: fixturePassword}},
		{"mechanism without password", map[string]string{EnvSASLMechanism: "PLAIN", EnvSASLUsername: "hexta"}},
		{"username without mechanism", map[string]string{EnvSASLUsername: "hexta"}},
		{"password without mechanism", map[string]string{EnvSASLPassword: fixturePassword}},
		{"TLS not a boolean", map[string]string{EnvTLS: "maybe"}},
		{"CA file without TLS", map[string]string{EnvTLSCAFile: notPEM}},
		{"missing CA file", map[string]string{EnvTLS: "true", EnvTLSCAFile: filepath.Join(t.TempDir(), "absent.pem")}},
		{"CA file without certificate", map[string]string{EnvTLS: "true", EnvTLSCAFile: notPEM}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := SecurityFromEnv(env(tc.values))
			if err == nil {
				t.Fatal("expected invalid settings to be rejected")
			}
			if strings.Contains(err.Error(), fixturePassword) {
				t.Fatal("the error disclosed the password")
			}
		})
	}
}

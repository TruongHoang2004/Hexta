package kafkatransport

import (
	"crypto/tls"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/tlsclient"
	"github.com/segmentio/kafka-go/sasl"
	"github.com/segmentio/kafka-go/sasl/plain"
	"github.com/segmentio/kafka-go/sasl/scram"
)

// SASL mechanisms accepted in Settings.Mechanism (case-insensitive).
const (
	MechanismPlain       = "PLAIN"
	MechanismScramSHA256 = "SCRAM-SHA-256"
	MechanismScramSHA512 = "SCRAM-SHA-512"
)

// Environment variables read by SettingsFromEnv. Every variable is optional; all unset keeps plaintext without SASL.
const (
	EnvSASLMechanism = "KAFKA_SASL_MECHANISM"
	EnvSASLUsername  = "KAFKA_SASL_USERNAME"
	EnvSASLPassword  = "KAFKA_SASL_PASSWORD"
	EnvTLS           = "KAFKA_TLS"
	EnvTLSCAFile     = "KAFKA_TLS_CA_FILE"
)

// Settings are the optional authentication and encryption settings for every Kafka connection of a process. The zero
// value connects in plaintext without authentication.
type Settings struct {
	// Mechanism is empty (no SASL), PLAIN, SCRAM-SHA-256 or SCRAM-SHA-512. PLAIN sends the password as is, so use it
	// only together with TLS.
	Mechanism string
	Username  string
	Password  string
	// TLS encrypts every connection and verifies the broker certificate against the system roots plus TLSCAFile.
	TLS bool
	// TLSCAFile is an optional PEM file of additional trusted CA certificates, such as a private CA. It requires TLS.
	TLSCAFile string
}

// SettingsFromEnv reads the KAFKA_SASL_* and KAFKA_TLS* variables. KAFKA_TLS accepts the strconv.ParseBool values;
// empty means false.
func SettingsFromEnv(getenv func(string) string) (Settings, error) {
	useTLS, err := parseBool(getenv(EnvTLS))
	if err != nil {
		return Settings{}, fmt.Errorf("%s must be true or false", EnvTLS)
	}
	return Settings{
		Mechanism: getenv(EnvSASLMechanism),
		Username:  getenv(EnvSASLUsername),
		Password:  getenv(EnvSASLPassword),
		TLS:       useTLS,
		TLSCAFile: getenv(EnvTLSCAFile),
	}, nil
}

// parseBool is strconv.ParseBool after trimming spaces, with the empty string meaning false.
func parseBool(value string) (bool, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return false, nil
	}
	return strconv.ParseBool(value)
}

// Security is validated connection security for the publisher and reader constructors. The zero value is plaintext
// without SASL, the behavior when no option is passed.
type Security struct {
	mechanism sasl.Mechanism
	tls       *tls.Config
}

// NewSecurity validates the settings and loads the CA file. Errors name the setting, never a credential value.
func NewSecurity(s Settings) (Security, error) {
	var sec Security
	name := strings.ToUpper(strings.TrimSpace(s.Mechanism))
	switch name {
	case "":
		if s.Username != "" || s.Password != "" {
			return Security{}, errors.New("kafka SASL username and password need a SASL mechanism")
		}
	case MechanismPlain, MechanismScramSHA256, MechanismScramSHA512:
		if s.Username == "" || s.Password == "" {
			return Security{}, fmt.Errorf("kafka SASL mechanism %s needs a username and a password", name)
		}
		if name == MechanismPlain {
			sec.mechanism = plain.Mechanism{Username: s.Username, Password: s.Password}
			break
		}
		algorithm := scram.SHA512
		if name == MechanismScramSHA256 {
			algorithm = scram.SHA256
		}
		mechanism, err := scram.Mechanism(algorithm, s.Username, s.Password)
		if err != nil {
			return Security{}, fmt.Errorf("kafka SASL %s credentials are invalid", name)
		}
		sec.mechanism = mechanism
	default:
		return Security{}, fmt.Errorf("kafka SASL mechanism must be %s, %s or %s", MechanismPlain, MechanismScramSHA256, MechanismScramSHA512)
	}
	caFile := strings.TrimSpace(s.TLSCAFile)
	if caFile != "" && !s.TLS {
		return Security{}, errors.New("kafka TLS CA file needs TLS enabled")
	}
	if s.TLS {
		config, err := tlsclient.Config(caFile)
		if err != nil {
			return Security{}, fmt.Errorf("kafka %w", err)
		}
		sec.tls = config
	}
	return sec, nil
}

// SecurityFromEnv is SettingsFromEnv followed by NewSecurity.
func SecurityFromEnv(getenv func(string) string) (Security, error) {
	settings, err := SettingsFromEnv(getenv)
	if err != nil {
		return Security{}, err
	}
	return NewSecurity(settings)
}

// Enabled reports whether SASL or TLS is configured.
func (s Security) Enabled() bool { return s.mechanism != nil || s.tls != nil }

// String describes the security without credentials, for startup logs.
func (s Security) String() string {
	mechanism := "no SASL"
	if s.mechanism != nil {
		mechanism = "SASL " + s.mechanism.Name()
	}
	if s.tls != nil {
		return mechanism + " over TLS"
	}
	return mechanism + " in plaintext"
}

// tlsConfig returns a copy per connection pool, so no caller shares a mutable config.
func (s Security) tlsConfig() *tls.Config {
	if s.tls == nil {
		return nil
	}
	return s.tls.Clone()
}

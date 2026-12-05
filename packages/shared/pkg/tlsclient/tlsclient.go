// Package tlsclient builds client TLS configurations for connections to private infrastructure such as Kafka and
// Redis on a remote data host.
package tlsclient

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"os"
	"strings"
)

// Config requires TLS 1.2 or later and verifies servers against the system roots plus the PEM certificates in caFile,
// which may be empty. Errors never include the file contents.
func Config(caFile string) (*tls.Config, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	caFile = strings.TrimSpace(caFile)
	if caFile == "" {
		return config, nil
	}
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, errors.New("TLS CA file cannot be read")
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("TLS CA file holds no PEM certificate")
	}
	config.RootCAs = pool
	return config, nil
}

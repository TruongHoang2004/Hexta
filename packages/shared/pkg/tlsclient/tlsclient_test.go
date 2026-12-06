package tlsclient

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
)

// writeCA writes a self-signed CA certificate as PEM and returns its path and parsed certificate.
func writeCA(t *testing.T) (string, *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "hexta-test-private-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return path, cert
}

func TestConfigWithoutCAFileUsesSystemRoots(t *testing.T) {
	config, err := Config("  ")
	if err != nil {
		t.Fatal(err)
	}
	if config.MinVersion != tls.VersionTLS12 || config.RootCAs != nil || config.InsecureSkipVerify {
		t.Fatalf("unexpected config: min version %x, custom roots %t, insecure %t", config.MinVersion, config.RootCAs != nil, config.InsecureSkipVerify)
	}
}

func TestConfigTrustsTheCAFile(t *testing.T) {
	path, ca := writeCA(t)
	config, err := Config(path)
	if err != nil {
		t.Fatal(err)
	}
	if config.MinVersion != tls.VersionTLS12 || config.InsecureSkipVerify {
		t.Fatal("TLS must stay verified at TLS 1.2 or later")
	}
	if _, err := ca.Verify(x509.VerifyOptions{Roots: config.RootCAs}); err != nil {
		t.Fatalf("the CA from the file is not trusted: %v", err)
	}
}

func TestConfigRejectsUnusableCAFiles(t *testing.T) {
	notPEM := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(notPEM, []byte("private-not-a-certificate"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"missing": filepath.Join(t.TempDir(), "absent.pem"), "not PEM": notPEM} {
		t.Run(name, func(t *testing.T) {
			_, err := Config(path)
			if err == nil {
				t.Fatal("expected an unusable CA file to be rejected")
			}
			if strings.Contains(err.Error(), "private-not-a-certificate") {
				t.Fatal("the error disclosed the file contents")
			}
		})
	}
}

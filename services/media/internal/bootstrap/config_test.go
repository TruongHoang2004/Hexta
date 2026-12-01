package bootstrap

import (
	"errors"
	"github.com/TruongHoang2004/Hexta/services/media/internal/fetch"
	"strings"
	"testing"
)

func env(values map[string]string) func(string) string {
	return func(k string) string { return values[k] }
}

func noFiles(string) ([]byte, error) { return nil, errors.New("no files") }

func baseEnv() map[string]string {
	return map[string]string{
		"MEDIA_DATABASE_URL":   "postgres://media@db/hexta_media",
		"MEDIA_INTERNAL_TOKEN": "internal-token-0123456789",
		"MEDIA_URL_KEY":        strings.Repeat("ab", 32),
		"R2_ACCOUNT_ID":        "acc123",
		"R2_ACCESS_KEY_ID":     "access",
		"R2_SECRET_ACCESS_KEY": "secret-access-key-0123",
		"R2_BUCKET":            "hexta-media",
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	c, err := LoadConfig(env(baseEnv()), noFiles)
	if err != nil {
		t.Fatal(err)
	}
	if c.Storage.Endpoint != "https://acc123.r2.cloudflarestorage.com" || c.RetentionDays != 180 || c.GRPCAddr != defaultGRPCAddr || c.HealthAddr != defaultHealthAddr || c.FFmpeg != "ffmpeg" {
		t.Fatal("defaults", c.Storage.Endpoint, c.RetentionDays)
	}
	e := baseEnv()
	e["MEDIA_S3_ENDPOINT"] = "http://127.0.0.1:9000"
	e["MEDIA_RETENTION_DAYS"] = "30"
	delete(e, "R2_ACCOUNT_ID")
	c, err = LoadConfig(env(e), noFiles)
	if err != nil || c.Storage.Endpoint != "http://127.0.0.1:9000" || c.RetentionDays != 30 {
		t.Fatal("overrides", err)
	}
}

func TestLoadConfigRejectsMissingOrInvalid(t *testing.T) {
	for _, mutate := range []func(map[string]string){
		func(e map[string]string) { delete(e, "MEDIA_DATABASE_URL") },
		func(e map[string]string) { delete(e, "MEDIA_INTERNAL_TOKEN") },
		func(e map[string]string) { e["MEDIA_INTERNAL_TOKEN"] = "short" },
		func(e map[string]string) { e["MEDIA_INTERNAL_TOKEN"] = "twenty-three-characters" },
		func(e map[string]string) { delete(e, "MEDIA_URL_KEY") },
		func(e map[string]string) { delete(e, "R2_BUCKET") },
		func(e map[string]string) { delete(e, "R2_SECRET_ACCESS_KEY") },
		func(e map[string]string) { delete(e, "R2_ACCOUNT_ID") },
		func(e map[string]string) { e["R2_ACCOUNT_ID"] = "evil.com/x" },
		func(e map[string]string) { e["MEDIA_RETENTION_DAYS"] = "0" },
		func(e map[string]string) { e["MEDIA_RETENTION_DAYS"] = "abc" },
	} {
		e := baseEnv()
		mutate(e)
		_, err := LoadConfig(env(e), noFiles)
		if err == nil {
			t.Fatal("invalid configuration accepted")
		}
		for _, v := range baseEnv() {
			if strings.Contains(err.Error(), v) {
				t.Fatal("error leaks a value")
			}
		}
	}
}

func TestLoadConfigLocalFetchHostsOnlyInLocalOrTest(t *testing.T) {
	e := baseEnv()
	e["MEDIA_FETCH_LOCAL_HOSTS"] = "mockplatform, minio.localhost"
	if _, err := LoadConfig(env(e), noFiles); err == nil {
		t.Fatal("local hosts must be refused without MEDIA_ENV")
	}
	e["MEDIA_ENV"] = "production"
	if _, err := LoadConfig(env(e), noFiles); err == nil {
		t.Fatal("local hosts must be refused in production")
	}
	delete(e, "MEDIA_FETCH_LOCAL_HOSTS")
	e["MEDIA_FETCH_CA_FILE"] = "/certs/mock.pem"
	if _, err := LoadConfig(env(e), noFiles); err == nil {
		t.Fatal("a CA file must be refused in production")
	}
	e["MEDIA_ENV"] = "local"
	e["MEDIA_FETCH_LOCAL_HOSTS"] = "mockplatform, minio.localhost"
	c, err := LoadConfig(env(e), noFiles)
	if err != nil || len(c.FetchLocal) != 2 || c.FetchLocal[0] != "mockplatform" || c.FetchLocal[1] != "minio.localhost" || c.FetchCAFile != "/certs/mock.pem" {
		t.Fatal("local config", err, c.FetchLocal)
	}
	for _, bad := range []string{"*.example.com", "mock:8090", "http://mock", "user@mock"} {
		e["MEDIA_FETCH_LOCAL_HOSTS"] = bad
		if _, err := LoadConfig(env(e), noFiles); err == nil {
			t.Fatal("must reject", bad)
		}
	}
	if c, err := LoadConfig(env(baseEnv()), noFiles); err != nil || len(c.FetchLocal) != 0 {
		t.Fatal("production default must have no local hosts", err)
	}
}

func TestFetcherTrustsOnlyAConfiguredCertificate(t *testing.T) {
	policy := fetch.Policy{Hosts: fetch.DefaultHosts, Local: []string{"mockplatform"}}
	if _, err := fetcher(Config{FetchCAFile: "/missing.pem"}, policy, noFiles); err == nil {
		t.Fatal("unreadable CA file must fail")
	}
	garbage := func(string) ([]byte, error) { return []byte("not a certificate"), nil }
	if _, err := fetcher(Config{FetchCAFile: "/bad.pem"}, policy, garbage); err == nil {
		t.Fatal("CA file without a certificate must fail")
	}
	if f, err := fetcher(Config{}, fetch.DefaultPolicy(), noFiles); err != nil || f == nil {
		t.Fatal("production fetcher", err)
	}
}

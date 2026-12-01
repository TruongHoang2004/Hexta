package bootstrap

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestLoadMediaConfig(t *testing.T) {
	const token = "media-internal-token-0123456789"
	files := map[string]string{"/run/secrets/media": token + "\n"}
	readFile := func(path string) ([]byte, error) {
		if v, ok := files[path]; ok {
			return []byte(v), nil
		}
		return nil, errors.New("missing")
	}
	for name, c := range map[string]struct {
		env     map[string]string
		enabled bool
		fails   bool
	}{
		"unset":                  {env: map[string]string{}},
		"address only":           {env: map[string]string{"MEDIA_GRPC_ADDR": "media:50052"}},
		"token only":             {env: map[string]string{"MEDIA_INTERNAL_TOKEN": token}},
		"both":                   {env: map[string]string{"MEDIA_GRPC_ADDR": "media:50052", "MEDIA_INTERNAL_TOKEN": token}, enabled: true},
		"token file":             {env: map[string]string{"MEDIA_GRPC_ADDR": "127.0.0.1:50052", "MEDIA_INTERNAL_TOKEN_FILE": "/run/secrets/media"}, enabled: true},
		"unreadable file":        {env: map[string]string{"MEDIA_GRPC_ADDR": "media:50052", "MEDIA_INTERNAL_TOKEN_FILE": "/nope"}, fails: true},
		"short token":            {env: map[string]string{"MEDIA_GRPC_ADDR": "media:50052", "MEDIA_INTERNAL_TOKEN": "short"}, fails: true},
		"address without port":   {env: map[string]string{"MEDIA_GRPC_ADDR": "media", "MEDIA_INTERNAL_TOKEN": token}, fails: true},
		"url instead of address": {env: map[string]string{"MEDIA_GRPC_ADDR": "http://media:50052", "MEDIA_INTERNAL_TOKEN": token}, fails: true},
	} {
		cfg, err := LoadMediaConfig(func(k string) string { return c.env[k] }, readFile)
		if (err != nil) != c.fails || cfg.Enabled != c.enabled {
			t.Fatal(name, cfg.Enabled, err)
		}
		if err != nil && strings.Contains(err.Error(), token) {
			t.Fatal(name, "error leaks the token")
		}
		if cfg.Enabled && string(cfg.Token) != token {
			t.Fatal(name, "token not loaded")
		}
	}
}

func TestDialMediaIsLazyAndSendsBearerToken(t *testing.T) {
	md, err := bearerToken("secret-token").GetRequestMetadata(context.Background())
	if err != nil || md["authorization"] != "Bearer secret-token" || bearerToken("x").RequireTransportSecurity() {
		t.Fatal("per-RPC credentials", md, err)
	}
	// Nothing listens here: creating the client must neither block nor fail.
	client, closeConn, err := DialMedia(MediaConfig{Enabled: true, Addr: "127.0.0.1:1", Token: []byte("secret-token")})
	if err != nil || client == nil {
		t.Fatal("dial", err)
	}
	if closeConn() != nil {
		t.Fatal("close")
	}
}

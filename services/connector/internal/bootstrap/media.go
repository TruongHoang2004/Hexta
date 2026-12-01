package bootstrap

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"

	mediav1 "github.com/TruongHoang2004/Hexta/packages/shared/gen/go/media/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// MediaConfig is the optional media service wiring. Enabled is false when MEDIA_GRPC_ADDR or MEDIA_INTERNAL_TOKEN
// (or its _FILE variant) is unset; the connector then registers no media and keeps placeholders.
type MediaConfig struct {
	Enabled bool
	Addr    string
	Token   []byte
}

// LoadMediaConfig reads MEDIA_GRPC_ADDR (host:port) and MEDIA_INTERNAL_TOKEN. Either one missing disables media; a
// value that is present but invalid is an error. Errors never include the token.
func LoadMediaConfig(getenv func(string) string, readFile func(string) ([]byte, error)) (MediaConfig, error) {
	addr := strings.TrimSpace(getenv("MEDIA_GRPC_ADDR"))
	tokenSet := strings.TrimSpace(getenv("MEDIA_INTERNAL_TOKEN")) != "" || getenv("MEDIA_INTERNAL_TOKEN_FILE") != ""
	if addr == "" || !tokenSet {
		return MediaConfig{}, nil
	}
	host, port, err := net.SplitHostPort(addr)
	if n, convErr := strconv.Atoi(port); err != nil || host == "" || convErr != nil || n < 1 || n > 65535 {
		return MediaConfig{}, errors.New("invalid MEDIA_GRPC_ADDR (want host:port)")
	}
	token, err := LoadSecret(getenv, readFile, "MEDIA_INTERNAL_TOKEN")
	if err != nil {
		return MediaConfig{}, err
	}
	return MediaConfig{Enabled: true, Addr: addr, Token: token}, nil
}

// bearerToken sends "authorization: Bearer <MEDIA_INTERNAL_TOKEN>" on every call. Media runs on the private compose
// network without TLS, the same as the AI service, so transport security is not required.
type bearerToken string

func (t bearerToken) GetRequestMetadata(context.Context, ...string) (map[string]string, error) {
	return map[string]string{"authorization": "Bearer " + string(t)}, nil
}

func (bearerToken) RequireTransportSecurity() bool { return false }

// DialMedia creates the media service client. grpc.NewClient does not block or connect: the first call connects, and
// an unreachable media service fails that call (bounded by the caller's context) instead of the connector start.
func DialMedia(cfg MediaConfig) (mediav1.MediaServiceClient, func() error, error) {
	conn, err := grpc.NewClient(cfg.Addr, grpc.WithTransportCredentials(insecure.NewCredentials()), grpc.WithPerRPCCredentials(bearerToken(cfg.Token)))
	if err != nil {
		return nil, nil, errors.New("invalid media service address")
	}
	return mediav1.NewMediaServiceClient(conn), conn.Close, nil
}

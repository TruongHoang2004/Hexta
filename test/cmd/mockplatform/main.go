// Command mockplatform serves the simulated Meta Graph API and Telegram Bot API for local runs and load tests.
//
// Environment:
//
//	MOCK_APP_SECRET_FILE  file with the Meta app secret shared with the connector (required)
//	MOCK_APP_ID           Meta app ID the connector and API use (default mock-app)
//	MOCK_CONNECTOR_URL    connector base URL for Facebook webhooks (default http://127.0.0.1:8091)
//	MOCK_LISTEN_ADDR      listen address (default 127.0.0.1:8090)
//	MOCK_PAGES            number of simulated Pages (default 3)
//	MOCK_ECHO             deliver message_echoes after Facebook sends (default true)
//	MOCK_TLS_ADDR         optional https listen address serving the same API; Facebook media URLs must be https
//	MOCK_TLS_HOSTS        comma-separated certificate names (default mockplatform,localhost)
//	MOCK_TLS_CERT_OUT     file the self-signed certificate is written to, so a local media service can trust it
//	MOCK_CONNECTOR_DB_URL optional read-only connector database URL: lists real tenants/connections and allows messaging real Facebook Pages
//	MOCK_API_DB_URL       optional read-only API database URL: tenant names for the console
//	MOCK_MEDIA_URL        https base Facebook attachment and profile picture URLs point to (e.g. https://mockplatform:8443)
//	MOCK_STATE_FILE       optional file that keeps Telegram bots and webhooks across restarts (written with mode 0600)
//	MOCK_TUNNEL_BOT_API_ONLY  true: requests through a tunnel or proxy reach only the Bot API and /healthz
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/TruongHoang2004/Hexta/test/mockplatform"
)

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	secret, err := os.ReadFile(os.Getenv("MOCK_APP_SECRET_FILE"))
	secret = []byte(strings.TrimSpace(string(secret)))
	if err != nil || len(secret) < 16 {
		log.Fatal("MOCK_APP_SECRET_FILE must name a file with at least 16 bytes")
	}
	pages, err := strconv.Atoi(env("MOCK_PAGES", "3"))
	if err != nil || pages < 1 || pages > 1000 {
		log.Fatal("MOCK_PAGES must be between 1 and 1000")
	}
	server, err := mockplatform.NewWithState(mockplatform.Config{AppID: env("MOCK_APP_ID", "mock-app"), AppSecret: secret, ConnectorURL: env("MOCK_CONNECTOR_URL", "http://127.0.0.1:8091"), Pages: pages, Echo: env("MOCK_ECHO", "true") == "true", MediaURL: env("MOCK_MEDIA_URL", ""), ConnectorDB: env("MOCK_CONNECTOR_DB_URL", ""), APIDB: env("MOCK_API_DB_URL", ""),
		StateFile: env("MOCK_STATE_FILE", ""), TunnelBotAPIOnly: env("MOCK_TUNNEL_BOT_API_ONLY", "false") == "true"})
	if err != nil {
		log.Fatal("MOCK_STATE_FILE: ", err)
	}
	addr := env("MOCK_LISTEN_ADDR", "127.0.0.1:8090")
	// No write timeout: injected latency can hold a send open past the connector's 15 s client timeout.
	srv := &http.Server{Addr: addr, Handler: server.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	if tlsAddr := env("MOCK_TLS_ADDR", ""); tlsAddr != "" {
		cert, err := selfSigned(strings.Split(env("MOCK_TLS_HOSTS", "mockplatform,localhost"), ","), env("MOCK_TLS_CERT_OUT", ""))
		if err != nil {
			log.Fatal("mock TLS certificate: ", err)
		}
		tlsSrv := &http.Server{Addr: tlsAddr, Handler: server.Handler(), TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
		go func() {
			<-ctx.Done()
			_ = tlsSrv.Close()
		}()
		go func() {
			log.Printf("mock platform https listening on %s", tlsAddr)
			if err := tlsSrv.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Fatal("mock platform https stopped: ", err)
			}
		}()
	}
	log.Printf("mock platform listening on %s with %d pages", addr, pages)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal("mock platform stopped: ", err)
	}
}

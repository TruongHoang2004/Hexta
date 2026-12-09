package bootstrap

import (
	"net"
	"os"
	"testing"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	messagingv1 "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/messaging/rpc"
	apigrpc "github.com/TruongHoang2004/Hexta/services/api/internal/present/grpc"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/TruongHoang2004/Hexta/services/api/internal/testutil"
	"google.golang.org/grpc"
	"gorm.io/gorm"
)

// startMessagingWrite runs the messaging command process's write boundary in-process, as production does in
// cmd/messaging-command, and points the ingress worker at it. The ingress worker no longer writes conversation tables
// itself, so an integration test that runs RunIngress needs this server to see inbound messages and delivery results.
func startMessagingWrite(t *testing.T, db *gorm.DB) {
	t.Helper()
	const token = "integration-write-token-24-chars-min"
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	inbound := service.NewIngressService(repository.NewIngressRepository(db))
	results := service.NewDeliveryService(repository.NewDeliveryRepository(db))
	messagingv1.RegisterMessagingWriteServiceServer(server, apigrpc.NewMessagingWriteServer(token, inbound, results, service.NewTurnMaintenanceService(repository.NewMessagingRepository(db))))
	go func() { _ = server.Serve(listener) }()
	previous := config.AppConfig
	config.AppConfig = &config.Config{}
	config.AppConfig.Messaging.WriteAddress, config.AppConfig.Messaging.WriteToken = listener.Addr().String(), token
	t.Cleanup(func() { config.AppConfig = previous; server.Stop() })
}

// ingressDatabase is the database connection the ingress worker runs with. When a restricted API role is configured
// (API_TEST_APP_ROLE_PASSWORD) the worker runs as production runs it, as that role: it can read conversation tables
// but cannot write them, so any write it still attempted would stall its consumers and fail the test. Otherwise it
// uses the test's own connection.
func ingressDatabase(t *testing.T, db *gorm.DB) *gorm.DB {
	t.Helper()
	if os.Getenv("API_TEST_APP_ROLE_PASSWORD") == "" {
		return db
	}
	return testutil.AppRoleDatabase(t, db)
}

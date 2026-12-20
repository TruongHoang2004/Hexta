package bootstrap

import (
	"context"
	"net"
	"strings"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/cache"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/media"
	messagingv1 "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/messaging/rpc"
	apigrpc "github.com/TruongHoang2004/Hexta/services/api/internal/present/grpc"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"gorm.io/gorm"
)

// maxWriteMessage bounds one forwarded event. Inbound events carry message text, so it is larger than the run
// callback's limit.
const maxWriteMessage = 1 << 20

// BuildMessagingWrite serves the messaging write boundary in the messaging command process: the gRPC endpoint through
// which the ingress worker applies consumed inbound messages and connector delivery results. The command process is
// the only one that writes conversation tables, so these two writers live here and not in the worker.
func BuildMessagingWrite() fx.Option {
	return fx.Options(
		fx.Provide(newInboundService, newDeliveryResultService, newTurnMaintenanceService),
		fx.Invoke(registerMessagingWrite),
	)
}

// newInboundService stores customer messages; it announces them to clients and deletes replaced avatars from media.
func newInboundService(db *gorm.DB, bus *cache.RealtimeBus, client *media.Client) *service.IngressService {
	svc := service.NewIngressService(repository.NewIngressRepository(db)).WithPublisher(bus)
	if client != nil {
		svc.WithMedia(client)
	}
	return svc
}

// newDeliveryResultService applies connector delivery results and announces committed changes.
func newDeliveryResultService(db *gorm.DB, bus *cache.RealtimeBus) *service.DeliveryService {
	return service.NewDeliveryService(repository.NewDeliveryRepository(db)).WithPublisher(bus)
}

// newTurnMaintenanceService runs the cascade of a settings change (send cancellation after a channel pause or
// disconnect) that the public API requests after its own transaction commits.
func newTurnMaintenanceService(repo *repository.MessagingRepository) *service.TurnMaintenanceService {
	return service.NewTurnMaintenanceService(repo)
}

func registerMessagingWrite(lc fx.Lifecycle, cfg *config.Config, inbound *service.IngressService, results *service.DeliveryService, maintenance *service.TurnMaintenanceService, logger *zap.SugaredLogger) {
	address, token := cfg.Messaging.WriteListenAddress, cfg.Messaging.WriteToken
	if address == "" || strings.Contains(address, "${") {
		logger.Warnw("Messaging write boundary disabled: messaging.write_listen_address is not configured")
		return
	}
	if len(token) < 24 {
		logger.Warnw("Messaging write boundary disabled: messaging.write_token is not configured")
		return
	}
	server := grpc.NewServer(grpc.MaxRecvMsgSize(maxWriteMessage))
	messagingv1.RegisterMessagingWriteServiceServer(server, apigrpc.NewMessagingWriteServer(token, inbound, results, maintenance))
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			listener, err := net.Listen("tcp", address)
			if err != nil {
				return err
			}
			go func() { _ = server.Serve(listener) }()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			stopped := make(chan struct{})
			go func() { server.GracefulStop(); close(stopped) }()
			select {
			case <-stopped:
			case <-ctx.Done():
				server.Stop()
			}
			return nil
		},
	})
}

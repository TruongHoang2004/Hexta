package bootstrap

import (
	"context"
	"net"
	"strings"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	aiv1 "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai/rpc"
	apigrpc "github.com/TruongHoang2004/Hexta/services/api/internal/present/grpc"
	"google.golang.org/grpc"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// BuildRunCallback serves the AI run completion callback (P8b) in the messaging command process (P10: that process
// only serves HTTP and this internal gRPC endpoint). The callback marks the bot worker's run due in the database,
// where the worker loop picks it up (P9b: the reply router loop is gone).
func BuildRunCallback() fx.Option {
	return fx.Options(
		fx.Provide(
			func(r *repository.MessagingRepository) repository.ReplyRouterStore { return r },
			func(s *service.ScriptService) service.ReplyScriptSource { return s },
			func(s *service.AIInstructionsService) service.AIInstructionsSource { return s },
			ai.NewRunClient,
			func(c *ai.RunClient) service.IReplyAIClient { return c },
			service.NewReplyRouterService,
		),
		fx.Invoke(registerRunCallback),
		fx.Invoke(func(lc fx.Lifecycle, client *ai.RunClient) {
			lc.Append(fx.Hook{OnStop: func(context.Context) error { return client.Close() }})
		}),
	)
}

// registerRunCallback serves the AI run completion callback (P8b) and the bot's live tools when messaging.run_callback_address is set and the
// internal AI token is configured; the router then polls only as a sparse fallback. It runs before the router starts.
func registerRunCallback(lc fx.Lifecycle, cfg *config.Config, router *service.ReplyRouterService, messaging *repository.MessagingRepository, db *gorm.DB, logger *zap.SugaredLogger) error {
	address, token := cfg.Messaging.RunCallbackAddress, cfg.AI.InternalToken
	if address == "" || strings.Contains(address, "${") {
		return nil
	}
	if len(token) < 24 {
		logger.Warnw("AI run callback disabled: ai.internal_token is not configured")
		return nil
	}
	server := grpc.NewServer(grpc.MaxRecvMsgSize(16 * 1024))
	aiv1.RegisterAIRunCallbackServiceServer(server, apigrpc.NewRunCallbackServer(token, router))
	router.UseRunCallback()
	// The bot answer model's live read-only tools share this internal endpoint and token (plan 2026-12-04).
	tools := service.NewBotToolService(messaging, repository.NewSalesRepository(db))
	// A tool the bot's published playbook turns off is refused here, whatever the model asks for.
	tools.UsePlaybooks(service.NewBotPlaybookService(repository.NewBotPlaybookRepository(db)))
	aiv1.RegisterAIToolServiceServer(server, apigrpc.NewToolServer(token, tools))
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
	return nil
}

package bootstrap

import (
	"context"
	"net"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	aiv1 "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai/rpc"
	apigrpc "github.com/TruongHoang2004/Hexta/services/api/internal/present/grpc"
	"google.golang.org/grpc"
	"gorm.io/gorm"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// replyRouterInterval is the idle wait between scans of due routing jobs.
const replyRouterInterval = time.Second

// BuildRunCallback serves the AI run completion callback (P8b) in the messaging command process (agent conversation
// P10: that process now only serves HTTP and this internal gRPC endpoint; the reply router loop runs in the ingress
// worker). The callback marks the run's job due in the database, where the router loop picks it up.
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

// buildIngressReplyRouter runs the bot reply router (MVP 5; runtime v1 tenants) in the ingress worker (P10). Several
// instances may run it: every decision is applied under the thread lock with a conditional proposal update, so a job
// is decided once. With the run callback configured (messaging.run_callback_address) it polls AI runs sparsely.
func buildIngressReplyRouter() fx.Option {
	return fx.Options(
		fx.Provide(func(cfg *config.Config, db *gorm.DB, store *repository.MessagingRepository, runs *ai.RunClient) *service.ReplyRouterService {
			scripts := service.NewScriptService(repository.NewScriptRepository(db), repository.NewTenantDBRepository(db))
			instructions := service.NewAIInstructionsService(repository.NewAIInstructionsRepository(db))
			router := service.NewReplyRouterService(store, scripts, instructions, runs)
			if addr := cfg.Messaging.RunCallbackAddress; addr != "" && !strings.Contains(addr, "${") && len(cfg.AI.InternalToken) >= 24 {
				router.UseRunCallback()
			}
			return router
		}),
		fx.Invoke(registerReplyRouter),
	)
}

// registerRunCallback serves the AI run completion callback (P8b) when messaging.run_callback_address is set and the
// internal AI token is configured; the router then polls only as a sparse fallback. It runs before the router starts.
func registerRunCallback(lc fx.Lifecycle, cfg *config.Config, router *service.ReplyRouterService, logger *zap.SugaredLogger) error {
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

func registerReplyRouter(lc fx.Lifecycle, router *service.ReplyRouterService, logger *zap.SugaredLogger) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer close(done)
				runReplyRouter(ctx, router, logger)
			}()
			return nil
		},
		OnStop: func(stopCtx context.Context) error {
			cancel()
			select {
			case <-done:
			case <-stopCtx.Done():
				return stopCtx.Err()
			}
			return nil
		},
	})
}

// runReplyRouter drains due jobs, then waits for the next interval. Failures are logged without payloads and retried.
func runReplyRouter(ctx context.Context, router *service.ReplyRouterService, logger *zap.SugaredLogger) {
	for {
		for ctx.Err() == nil {
			seen, decided, err := router.RouteDue(ctx)
			if err != nil && ctx.Err() == nil {
				logger.Warnw("Reply router run failed", "detail", err.GetDetail())
			}
			if decided > 0 {
				logger.Infow("Routed customer messages", "decided", decided)
			}
			if seen < service.ReplyRouterBatch || decided == 0 {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-router.Wakeups():
		case <-time.After(replyRouterInterval):
		}
	}
}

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

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// replyRouterInterval is the idle wait between scans of due routing jobs.
const replyRouterInterval = time.Second

// BuildReplyRouter runs the bot reply router (MVP 5) in the messaging command process, which owns conversation
// writes. Several instances may run it: every decision is applied under the thread lock with a conditional
// proposal update, so a job is decided once.
func BuildReplyRouter() fx.Option {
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

func registerReplyRouter(lc fx.Lifecycle, router *service.ReplyRouterService, client *ai.RunClient, logger *zap.SugaredLogger) {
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
			return client.Close()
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

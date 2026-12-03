package bootstrap

import (
	"context"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// BuildIngressWorker composes the API background worker (cmd/ingress): the Kafka consumers (inbound messages,
// delivery results, conversation view), the domain event outbox relay, the 24-hour turn expiry job and the AI
// knowledge sync job. It serves no HTTP. The bot reply router stays in the messaging command process. The app must
// also provide *gorm.DB (BuildDatabase) and the logger.
func BuildIngressWorker() fx.Option {
	return fx.Options(
		fx.Provide(
			func() *config.Config { return config.AppConfig },
			repository.NewMessagingRepository,
			repository.NewKnowledgeRepository,
			func(r *repository.KnowledgeRepository) repository.KnowledgeSyncStore { return r },
		),
		BuildOutbox(),
		BuildTurnExpiry(),
		// The run client's close hook is registered before knowledge sync, so sync stops before the client closes.
		buildAIRunClient(),
		BuildKnowledgeSync(),
		fx.Invoke(registerIngressConsumers),
	)
}

// buildAIRunClient owns the AI run client of a process without the reply router (which provides and closes its own).
func buildAIRunClient() fx.Option {
	return fx.Options(
		fx.Provide(ai.NewRunClient),
		fx.Invoke(func(lc fx.Lifecycle, client *ai.RunClient) {
			lc.Append(fx.Hook{OnStop: func(context.Context) error { return client.Close() }})
		}),
	)
}

// registerIngressConsumers runs the Kafka consumers for the process lifetime. A consumer failure (it already retries
// every business error) shuts the process down with exit code 1, as the standalone consumer process did.
func registerIngressConsumers(lc fx.Lifecycle, db *gorm.DB, shutdown fx.Shutdowner, logger *zap.SugaredLogger) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer close(done)
				if err := RunIngress(ctx, db); err != nil && ctx.Err() == nil {
					logger.Errorw("Ingress consumer stopped; check configuration and infrastructure")
					_ = shutdown.Shutdown(fx.ExitCode(1))
				}
			}()
			return nil
		},
		OnStop: func(stopCtx context.Context) error {
			cancel()
			select {
			case <-done:
				return nil
			case <-stopCtx.Done():
				return stopCtx.Err()
			}
		},
	})
}

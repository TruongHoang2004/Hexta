package bootstrap

import (
	"context"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/kafkatransport"
	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/outbox"
	"github.com/TruongHoang2004/Hexta/services/publishing/config"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const outboxPollInterval = time.Second

// BuildOutbox runs the outbox relay for the named outbox tables (none names every table). Each bounded context owns
// its own outbox (DDD plan phase 2.2): the ingress worker relays core, conversation and bot; the publishing worker
// relays publishing. HTTP processes only write outbox rows.
func BuildOutbox(tables ...string) fx.Option {
	return fx.Options(
		fx.Provide(func(db *gorm.DB) repository.IOutboxRepository { return repository.NewOutboxRepository(db, tables...) }),
		fx.Invoke(registerOutboxRelay),
	)
}

// registerOutboxRelay runs the relay for the process lifetime. Without brokers it stays off and events remain pending;
// invalid kafka.* security settings fail startup.
func registerOutboxRelay(lc fx.Lifecycle, cfg *config.Config, store repository.IOutboxRepository, logger *zap.SugaredLogger) error {
	brokers := strings.TrimSpace(cfg.Kafka.Brokers)
	if brokers == "" {
		logger.Info("Outbox relay disabled: kafka.brokers is not configured; domain events stay pending")
		return nil
	}
	security, err := kafkaSecurity(cfg)
	if err != nil {
		return err
	}
	logger.Infow("Outbox relay Kafka connection", "security", security.String())
	publisher := kafkatransport.NewMultiTopicPublisher(strings.Split(brokers, ","), kafkatransport.WithSecurity(security))
	relay := outbox.NewRelay(store, publisher)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer close(done)
				runOutboxRelay(ctx, relay, logger)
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
			return publisher.Writer.Close()
		},
	})
	return nil
}

// runOutboxRelay drains due events, then polls. Errors are logged without payloads and retried by lease expiry/backoff.
func runOutboxRelay(ctx context.Context, relay *outbox.Relay, logger *zap.SugaredLogger) {
	for {
		claimed, err := relay.RelayOne(ctx)
		if err != nil && ctx.Err() == nil {
			logger.Warnw("Outbox relay attempt failed", "detail", err.GetDetail())
		}
		if claimed && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(outboxPollInterval):
		}
	}
}

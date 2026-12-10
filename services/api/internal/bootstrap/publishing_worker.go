package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/TruongHoang2004/Hexta/packages/shared/pkg/outbox"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/publishing"
	"github.com/TruongHoang2004/Hexta/packages/shared/kafkatransport"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/media"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

const (
	publishingResultGroup      = "hexta-api-publishing-result-v1"
	publishingDispatchInterval = time.Second
	publishingReapInterval     = time.Minute
	publishingReleaseInterval  = time.Hour
)

// BuildPublishingWorker composes cmd/publishing-worker: the dispatcher, the result consumer and the overdue attempt
// reaper. Several instances may run; due posts are taken with SKIP LOCKED.
func BuildPublishingWorker() fx.Option {
	return fx.Options(
		// Queries carry post text; keep SQL out of the logs.
		fx.Decorate(silenceSQL),
		fx.Provide(func() *config.Config { return config.AppConfig }),
		// publishing_outbox is relayed here, not by the ingress worker, so publishing no longer depends on ingress.
		BuildOutbox(outbox.Publishing),
		fx.Invoke(registerPublishingWorker),
	)
}

func registerPublishingWorker(lc fx.Lifecycle, cfg *config.Config, db *gorm.DB, shutdown fx.Shutdowner, logger *zap.SugaredLogger) error {
	if strings.TrimSpace(cfg.Kafka.Brokers) == "" {
		return errors.New("kafka.brokers required")
	}
	brokers := strings.Split(strings.TrimSpace(cfg.Kafka.Brokers), ",")
	security, err := kafkaSecurity(cfg)
	if err != nil {
		return err
	}
	// The monolith worker reads channels and workspace status from the shared database; the standalone worker lives in
	// services/publishing and reads them through the workspace directory and its channel projection.
	posts := service.NewPublishingDispatchService(repository.NewPublishingDispatchRepositoryWith(db, repository.NewCorePublishingDirectory(db)),
		service.ChannelSettings{PublishingEnabled: cfg.Facebook.PublishingEnabled})
	if cfg.Media.GRPCAddr != "" && !strings.Contains(cfg.Media.GRPCAddr, "${") {
		client, err := media.NewClient(cfg.Media.GRPCAddr, cfg.Media.InternalToken)
		if err != nil {
			return err
		}
		lc.Append(fx.Hook{OnStop: func(context.Context) error { return client.Close() }})
		posts.WithMedia(client)
	}
	logger.Infow("Publishing worker started", "dispatching", cfg.Facebook.PublishingEnabled, "kafka_security", security.String())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{}, 4)
	// every runs step until it reports nothing more to do, then waits.
	every := func(interval time.Duration, step func() (bool, *apperrors.Error)) {
		defer func() { done <- struct{}{} }()
		for ctx.Err() == nil {
			more, err := step()
			if err != nil && ctx.Err() == nil {
				logger.Warnw("Publishing worker step failed", "detail", err.GetDetail())
			}
			if more && err == nil {
				continue
			}
			select {
			case <-ctx.Done():
			case <-time.After(interval):
			}
		}
	}
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go every(publishingDispatchInterval, func() (bool, *apperrors.Error) { return posts.DispatchOne(ctx) })
			go every(publishingReapInterval, func() (bool, *apperrors.Error) { return false, posts.ReapOverdue(ctx) })
			go every(publishingReleaseInterval, func() (bool, *apperrors.Error) { return false, posts.ReleasePhotos(ctx) })
			go func() {
				defer func() { done <- struct{}{} }()
				reader := kafkatransport.NewTopicReader(brokers, publishingResultGroup, publishing.PublishCompletedTopic, kafkatransport.WithSecurity(security))
				defer reader.Close()
				err := consumeTopic(ctx, reader, repository.NewDeliveryRepository(db).Quarantine, func(value []byte) (bool, func() *apperrors.Error) {
					var e publishing.PublishCompleted
					if json.Unmarshal(value, &e) != nil || e.Validate() != nil {
						return false, nil
					}
					return true, func() *apperrors.Error { return posts.ConsumeResult(ctx, e) }
				})
				if err != nil && ctx.Err() == nil {
					logger.Errorw("Publishing result consumer stopped; check configuration and infrastructure")
					_ = shutdown.Shutdown(fx.ExitCode(1))
				}
			}()
			return nil
		},
		OnStop: func(stopCtx context.Context) error {
			cancel()
			for range 4 {
				select {
				case <-done:
				case <-stopCtx.Done():
					return stopCtx.Err()
				}
			}
			return nil
		},
	})
	return nil
}

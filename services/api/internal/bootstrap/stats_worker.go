package bootstrap

import (
	"context"
	"time"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"go.uber.org/fx"
	"go.uber.org/zap"
)

// statsRollupInterval is how often the worker refreshes the statistics rollup. Dashboards read hourly buckets and say how
// far the rollup has reached, so a few minutes of delay costs nothing.
const statsRollupInterval = 5 * time.Minute

// BuildStatsWorker keeps the tenant statistics rollup current (EPIC-012). It reads the conversation tables and writes
// only the stats_* tables, so any role that may read the conversation tables can run it; several instances are safe
// because the repository lets one rollup proceed at a time.
func BuildStatsWorker() fx.Option {
	return fx.Options(
		fx.Provide(
			fx.Annotate(repository.NewStatsRepository, fx.As(new(repository.StatsRollupStore))),
			service.NewStatsRollupService,
		),
		fx.Invoke(registerStatsRollup),
	)
}

func registerStatsRollup(lc fx.Lifecycle, rollup *service.StatsRollupService, logger *zap.SugaredLogger) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer close(done)
				runStatsRollup(ctx, rollup, logger)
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

// runStatsRollup rolls up once at start (which also catches up after downtime), then on every interval. A failure is
// logged without payloads and retried at the next tick: the rollup is derived data and the next run repeats its window.
func runStatsRollup(ctx context.Context, rollup *service.StatsRollupService, logger *zap.SugaredLogger) {
	for {
		hours, err := rollup.RunOnce(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			logger.Warnw("Statistics rollup failed", "detail", err.GetDetail())
		case hours > 0:
			logger.Infow("Statistics rollup refreshed", "hours", hours)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(statsRollupInterval):
		}
	}
}

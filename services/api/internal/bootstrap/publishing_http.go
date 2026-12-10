package bootstrap

import (
	"context"
	"errors"
	"strings"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/workspace"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/middleware"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/router"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/gin-gonic/gin"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// newWorkspaceClient builds the client of the core workspace directory; the standalone publishing service cannot start
// without it.
func newWorkspaceClient(cfg *config.Config) (*workspace.Client, error) {
	base := strings.TrimSpace(cfg.WorkspaceDirectory.BaseURL)
	if base == "" || strings.Contains(base, "${") {
		return nil, errors.New("workspace_directory.base_url (WORKSPACE_DIRECTORY_URL) is required for the standalone publishing service")
	}
	return workspace.NewClient(base, cfg.WorkspaceDirectory.InternalToken)
}

// publishingDirectory selects how publishing reads other bounded contexts: through core's workspace directory and the
// local channel projection when workspace_directory.base_url is set (its own database), otherwise from the shared
// database as inside the monolith.
func publishingDirectory(cfg *config.Config, db *gorm.DB) (repository.PublishingDirectory, error) {
	base := strings.TrimSpace(cfg.WorkspaceDirectory.BaseURL)
	if base == "" || strings.Contains(base, "${") {
		return repository.NewCorePublishingDirectory(db), nil
	}
	client, err := newWorkspaceClient(cfg)
	if err != nil {
		return nil, err
	}
	return repository.NewRefsPublishingDirectory(db, client), nil
}

// BuildPublishingHTTP composes cmd/publishing-http, the publishing API of the standalone service (DDD plan phase 3):
// the publishing routes on their own database, JWT checked statelessly, membership asked of core, and the channel
// read model kept from hexta.channels.events.v1.
func BuildPublishingHTTP() fx.Option {
	return fx.Options(
		// Queries carry post text; keep SQL out of the logs.
		fx.Decorate(silenceSQL),
		fx.Provide(func() *config.Config { return config.AppConfig }),
		fx.Provide(
			newWorkspaceClient,
			func(client *workspace.Client) middleware.WorkspaceScope { return client },
			func(cfg *config.Config, db *gorm.DB) (repository.PublishingDirectory, error) {
				return publishingDirectory(cfg, db)
			},
			func(db *gorm.DB, dir repository.PublishingDirectory) repository.PublishingGroupStore {
				return repository.NewPublishingGroupRepositoryWith(db, dir)
			},
			func(db *gorm.DB, dir repository.PublishingDirectory) repository.PublishingPostStore {
				return repository.NewPublishingPostRepositoryWith(db, dir)
			},
			newChannelSettings,
			newMediaClient,
			ai.NewCaptionClient,
			service.NewPublishingGroupService,
			newPublishingPostService,
			controller.NewPublishingGroupController,
			controller.NewPublishingPostController,
			func(cfg *config.Config) router.Authenticator {
				return middleware.NewStatelessAuthMiddleware(cfg.JWT.AccessTokenSecret)
			},
			func(scope middleware.WorkspaceScope) router.TenantRequirer {
				return middleware.NewDirectoryTenantMiddleware(scope)
			},
		),
		BuildValidator(),
		fx.Provide(newRouter),
		fx.Provide(fx.Annotate(router.CreatePublicRouterGroup, fx.ResultTags(`name:"public"`))),
		fx.Provide(fx.Annotate(router.CreatePrivateRouterGroup, fx.ResultTags(`name:"private"`))),
		fx.Invoke(func(params router.Params) {
			params.Public.GET("/health", func(c *gin.Context) { c.JSON(200, gin.H{"status": "ok"}) })
		}),
		fx.Invoke(router.RegisterPublishingRoutes),
		fx.Invoke(registerPublishingChannelConsumer),
		ServerModule,
	)
}

// registerPublishingChannelConsumer follows channel.changed for the process lifetime. Without brokers it stays off and
// the channel projection is only as fresh as the last backfill; invalid kafka.* security settings fail startup.
func registerPublishingChannelConsumer(lc fx.Lifecycle, cfg *config.Config, db *gorm.DB, shutdown fx.Shutdowner, logger *zap.SugaredLogger) error {
	brokers := strings.TrimSpace(cfg.Kafka.Brokers)
	if brokers == "" {
		logger.Info("Channel consumer disabled: kafka.brokers is not configured")
		return nil
	}
	security, err := kafkaSecurity(cfg)
	if err != nil {
		return err
	}
	refs := repository.NewPublishingChannelRefRepository(db)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer close(done)
				if err := RunPublishingChannelConsumer(ctx, strings.Split(brokers, ","), security, refs, logger); err != nil && ctx.Err() == nil {
					logger.Errorw("Channel consumer stopped; check configuration and infrastructure")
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
	return nil
}

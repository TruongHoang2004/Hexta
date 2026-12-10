package bootstrap

import (
	"context"

	"github.com/TruongHoang2004/Hexta/services/publishing/config"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/infrastructure/ai"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/infrastructure/media"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/present/http/validator"
	"github.com/TruongHoang2004/Hexta/services/publishing/internal/repository"
	"go.uber.org/fx"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// silenceSQL shares the connection pool but logs no SQL statements, slow queries or query errors (they carry post text).
func silenceSQL(db *gorm.DB) *gorm.DB {
	return db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
}

// newMediaClient connects to the media service from media.grpc_addr; without an address the client is unconfigured.
func newMediaClient(lc fx.Lifecycle, cfg *config.Config) (*media.Client, error) {
	client, err := media.NewClient(cfg.Media.GRPCAddr, cfg.Media.InternalToken)
	if err != nil {
		return nil, err
	}
	lc.Append(fx.Hook{OnStop: func(context.Context) error { return client.Close() }})
	return client, nil
}

func newChannelSettings(cfg *config.Config) service.ChannelSettings {
	return service.ChannelSettings{PublishingEnabled: cfg.Facebook.PublishingEnabled}
}

// newPublishingPostService lets posts carry photos stored by the media service.
func newPublishingPostService(store repository.PublishingPostStore, settings service.ChannelSettings, client *media.Client, captions *ai.CaptionClient) *service.PublishingPostService {
	return service.NewPublishingPostService(store, settings).WithMedia(client).WithCaptions(captions)
}

// BuildValidator wires the request validator.
func BuildValidator() fx.Option {
	return fx.Options(
		fx.Provide(validator.NewValidator),
		fx.Invoke(validator.RegisterDecimalTypeFunc),
		fx.Invoke(validator.RegisterValidations),
	)
}

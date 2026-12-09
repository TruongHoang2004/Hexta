package bootstrap

import (
	"context"
	"strings"

	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/cache"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/connector"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/media"
	messagingwrite "github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/messaging"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"go.uber.org/fx"
)

func BuildService() fx.Option {
	return fx.Provide(
		service.NewTenantOnboardingService,
		func() *config.Config { return config.AppConfig },
		service.NewBaseService,
		service.NewSalesService,
		service.NewOrderCaseService,
		service.NewWorkflowService,
		service.NewOverviewService,
		newMediaClient,
		newMessagingQueryService,
		newMessagingCommandService,
		newMessagingWriteClient,
		newChannelService,
		newChannelSettings,
		service.NewScriptService,
		newReplySettingsService,
		service.NewKnowledgeService,
		service.NewQuickReplyService,
		service.NewPublishingGroupService,
		newPublishingPostService,
		service.NewAIInstructionsService,
		service.NewBotPlaybookService,
		service.NewBotPlaygroundService,
		service.NewAgentService,
		// Member emails are display data for the script permission screen, read from the DB repository.
		func(r *repository.TenantRepository) service.ScriptMemberDirectory { return r },
		fx.Annotate(
			connector.NewClient,
			fx.As(new(service.IChannelConnector)),
		),
		service.NewHealthService,
		service.NewAuthService,
		service.NewTenantService,
		fx.Annotate(
			service.NewInventoryService,
			fx.As(new(service.IInventoryService)),
		),
		fx.Annotate(
			service.NewOrderService,
			fx.As(new(service.IOrderService)),
		),
		fx.Annotate(
			ai.NewConsultClient,
			fx.As(new(service.IConsultClient)),
		),
		fx.Annotate(
			ai.NewPreviewClient,
			fx.As(new(service.AIPreviewer)),
		),
		ai.NewCaptionClient,
		fx.Annotate(
			service.NewConsultantService,
			fx.As(new(service.IAIAgentService)),
		),
	)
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

// newMessagingQueryService resolves attachment and avatar URLs through the media service.
func newMessagingQueryService(repo repository.MessagingQueryStore, client *media.Client) *service.MessagingQueryService {
	return service.NewMessagingQueryService(repo).WithMedia(client)
}

// newMessagingCommandService announces committed messages to connected clients over the realtime bus.
func newMessagingCommandService(repo repository.MessagingStore, bus *cache.RealtimeBus, client *media.Client) *service.MessagingCommandService {
	return service.NewMessagingCommandService(repo).WithPublisher(bus).WithMedia(client)
}

// newMessagingWriteClient connects to the messaging command process's write boundary (messaging.write_address). The
// public API holds no write access to conversation tables, so cascades of its settings changes go through it.
func newMessagingWriteClient(lc fx.Lifecycle, cfg *config.Config) (*messagingwrite.Client, error) {
	client, err := messagingwrite.NewClient(cfg.Messaging.WriteAddress, cfg.Messaging.WriteToken)
	if err != nil {
		return nil, err
	}
	lc.Append(fx.Hook{OnStop: func(context.Context) error { return client.Close() }})
	return client, nil
}

// newChannelService cancels a paused or disconnected connection's undelivered sends in the command process.
func newChannelService(store repository.ChannelStore, connector service.IChannelConnector, settings service.ChannelSettings, writer *messagingwrite.Client) *service.ChannelService {
	return service.NewChannelService(store, connector, settings).WithMaintenance(writer)
}

// newReplySettingsService realigns turns in the command process after a bot, inbox or reply mode change commits.
func newReplySettingsService(store repository.ReplySettingsStore, writer *messagingwrite.Client) *service.ReplySettingsService {
	return service.NewReplySettingsService(store).WithMaintenance(writer)
}

// newChannelSettings allows OAuth redirects only to the configured frontend origin (plus localhost outside production).
func newChannelSettings(cfg *config.Config) service.ChannelSettings {
	settings := service.ChannelSettings{AppID: cfg.Facebook.AppID, GraphVersion: cfg.Facebook.GraphVersion, DialogURL: cfg.Facebook.DialogURL, TestPlatformEnabled: cfg.Channels.TestPlatformEnabled, PublishingEnabled: cfg.Facebook.PublishingEnabled}
	if origin := strings.TrimRight(cfg.Server.FrontendURL, "/"); origin != "" {
		settings.AllowedOrigins = append(settings.AllowedOrigins, origin)
	}
	if !cfg.Server.Production {
		settings.AllowedOrigins = append(settings.AllowedOrigins, "http://localhost:3000", "http://127.0.0.1:3000")
	}
	return settings
}

// newPublishingPostService lets posts carry photos stored by the media service.
func newPublishingPostService(store repository.PublishingPostStore, settings service.ChannelSettings, client *media.Client, captions *ai.CaptionClient) *service.PublishingPostService {
	return service.NewPublishingPostService(store, settings).WithMedia(client).WithCaptions(captions)
}

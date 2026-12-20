package bootstrap

import (
	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/controller"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/validator"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"gorm.io/gorm"

	"go.uber.org/fx"
)

func BuildController() fx.Option {
	return fx.Options(
		fx.Provide(controller.NewBaseController),
		fx.Provide(controller.NewSalesController),
		fx.Provide(controller.NewOrderCaseController),
		fx.Provide(controller.NewWorkflowController),
		fx.Provide(controller.NewOverviewController),
		fx.Provide(controller.NewStatsController),
		fx.Provide(controller.NewMessagingQueryController),
		fx.Provide(controller.NewMessagingCommandController),
		fx.Provide(controller.NewConversationStreamController),
		fx.Provide(controller.NewChannelController),
		fx.Provide(controller.NewScriptController),
		fx.Provide(controller.NewReplySettingsController),
		fx.Provide(controller.NewKnowledgeController),
		fx.Provide(controller.NewQuickReplyController),
		fx.Provide(controller.NewPublishingGroupController),
		fx.Provide(controller.NewPublishingPostController),
		fx.Provide(controller.NewAIInstructionsController),
		fx.Provide(controller.NewBotPlaybookController),
		fx.Provide(controller.NewBotPlaygroundController),
		fx.Provide(controller.NewAgentController),
		fx.Provide(func(db *gorm.DB, cfg *config.Config) *controller.WorkspaceDirectoryController {
			return controller.NewWorkspaceDirectoryController(repository.NewCoreWorkspaceDirectory(db), cfg.WorkspaceDirectory.InternalToken)
		}),
		fx.Provide(func(db *gorm.DB) *controller.CatalogToolsController {
			return controller.NewCatalogToolsController(repository.NewSalesRepository(db))
		}),
		fx.Provide(controller.NewHealthController),
		fx.Provide(controller.NewAuthController),
		fx.Provide(controller.NewTenantController),
		fx.Provide(controller.NewTenantOnboardingController),
		fx.Provide(controller.NewAIController),
	)
}

func BuildValidator() fx.Option {
	return fx.Options(
		fx.Provide(validator.NewValidator),
		fx.Invoke(validator.RegisterDecimalTypeFunc),
		fx.Invoke(validator.RegisterValidations),
	)
}

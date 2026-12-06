package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/agent"
	"github.com/TruongHoang2004/Hexta/packages/shared/kafkatransport"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/config"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/ai"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/botaction"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/bottoken"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"go.uber.org/fx"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// botWorkerGroup is the bot worker's consumer group on hexta.agent.events.v1.
const (
	botWorkerGroup    = "hexta-bot-worker-v1"
	botWorkerInterval = time.Second
)

// botActionsAdapter maps the HTTP client's errors to the bot runtime's outcomes.
type botActionsAdapter struct{ client *botaction.Client }

func (a botActionsAdapter) Send(ctx context.Context, tenant, agent, turn string, input types.BotSendInput) (string, error) {
	result, err := a.client.Send(ctx, tenant, agent, turn, input)
	switch {
	case errors.Is(err, botaction.ErrStale):
		return "", service.ErrBotActionStale
	case errors.Is(err, botaction.ErrRefused):
		return "", service.ErrBotActionRefused
	case err != nil:
		return "", err
	}
	return result.Status, nil
}

func (a botActionsAdapter) Handoff(ctx context.Context, tenant, agent, turn string, expectedVersion int64, reason string) error {
	return a.client.Handoff(ctx, tenant, agent, turn, expectedVersion, reason)
}

// BuildBotWorker composes cmd/bot-worker (agent conversation P8c/P8d): the agent event consumer and the loop that
// advances waiting AI runs. It needs KAFKA_BROKERS, the AI run address, messaging.command_url and the bot token secret.
func BuildBotWorker() fx.Option {
	return fx.Options(
		fx.Decorate(silenceSQL),
		fx.Provide(func() *config.Config { return config.AppConfig }),
		fx.Invoke(registerBotWorker),
	)
}

func newBotRuntime(cfg *config.Config, db *gorm.DB) (*service.BotRuntimeService, *ai.RunClient, error) {
	secret := cfg.Messaging.BotTokenSecret
	if strings.Contains(secret, "${") || secret == cfg.JWT.AccessTokenSecret || secret == cfg.JWT.RefreshTokenSecret {
		return nil, nil, errors.New("messaging.bot_token_secret must be its own secret")
	}
	signer, err := bottoken.New(secret)
	if err != nil {
		return nil, nil, err
	}
	client, err := botaction.New(cfg.Messaging.CommandURL, signer)
	if err != nil {
		return nil, nil, err
	}
	runs, err := ai.NewRunClient(cfg)
	if err != nil {
		return nil, nil, err
	}
	store := repository.NewMessagingRepository(db)
	scripts := service.NewScriptService(repository.NewScriptRepository(db), repository.NewTenantDBRepository(db))
	instructions := service.NewAIInstructionsService(repository.NewAIInstructionsRepository(db))
	router := service.NewReplyRouterService(store, scripts, instructions, runs)
	// Each AI bot words its replies with its own published playbook (tenant bot customization P1).
	router.UsePlaybooks(service.NewBotPlaybookService(repository.NewBotPlaybookRepository(db)))
	if addr := cfg.Messaging.RunCallbackAddress; addr != "" && !strings.Contains(addr, "${") {
		// The AI service calls back to messaging-command, which wakes the bot worker's runs too (P8b).
		router.UseRunCallback()
	}
	return service.NewBotRuntimeService(store, router, botActionsAdapter{client}), runs, nil
}

func registerBotWorker(lc fx.Lifecycle, cfg *config.Config, db *gorm.DB, shutdown fx.Shutdowner, logger *zap.SugaredLogger) error {
	runtime, runs, err := newBotRuntime(cfg, db)
	if err != nil {
		return err
	}
	brokers := strings.Split(strings.TrimSpace(cfg.Kafka.Brokers), ",")
	if cfg.Kafka.Brokers == "" {
		return errors.New("kafka.brokers required")
	}
	security, err := kafkaSecurity(cfg)
	if err != nil {
		return err
	}
	logger.Infow("Bot worker Kafka connection", "security", security.String())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{}, 2)
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go func() {
				defer func() { done <- struct{}{} }()
				reader := kafkatransport.NewTopicReader(brokers, botWorkerGroup, agent.AgentEventTopic, kafkatransport.WithSecurity(security))
				defer reader.Close()
				// Envelopes that fail validation are skipped (the producer never publishes them); offsets commit
				// after the decision is recorded.
				err := consumeTopic(ctx, reader, func(context.Context, string, string) error { return nil }, func(value []byte) (bool, func() *apperrors.Error) {
					var e agent.AgentEvent
					if json.Unmarshal(value, &e) != nil || e.Validate() != nil {
						return false, nil
					}
					return true, func() *apperrors.Error { return runtime.HandleEvent(ctx, e) }
				})
				if err != nil && ctx.Err() == nil {
					logger.Errorw("Bot worker consumer stopped; check configuration and infrastructure")
					_ = shutdown.Shutdown(fx.ExitCode(1))
				}
			}()
			go func() {
				defer func() { done <- struct{}{} }()
				for ctx.Err() == nil {
					if _, err := runtime.RunDue(ctx); err != nil && ctx.Err() == nil {
						logger.Warnw("Bot worker step failed", "detail", err.GetDetail())
					}
					select {
					case <-ctx.Done():
					case <-time.After(botWorkerInterval):
					}
				}
			}()
			return nil
		},
		OnStop: func(stopCtx context.Context) error {
			cancel()
			for range 2 {
				select {
				case <-done:
				case <-stopCtx.Done():
					return stopCtx.Err()
				}
			}
			return runs.Close()
		},
	})
	return nil
}

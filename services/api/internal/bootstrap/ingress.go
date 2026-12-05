package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/packages/shared/kafkatransport"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/service"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/cache"
	"github.com/TruongHoang2004/Hexta/services/api/internal/infrastructure/media"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/segmentio/kafka-go"
	"gorm.io/gorm"
	"os"
	"strings"
	"time"
)

// RunIngress runs the API-owned Kafka consumers of the ingress worker (BuildIngressWorker). It consumes inbound
// messages, connector delivery results (which also report credential expiry) and conversation changes; any consumer
// failure stops the process.
func RunIngress(ctx context.Context, db *gorm.DB) error {
	if os.Getenv("KAFKA_BROKERS") == "" {
		return errors.New("KAFKA_BROKERS required")
	}
	brokers := strings.Split(os.Getenv("KAFKA_BROKERS"), ",")
	// Optional SASL/TLS from KAFKA_SASL_* and KAFKA_TLS*; unset keeps plaintext.
	security, err := kafkatransport.SecurityFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	store := repository.NewIngressRepository(db)
	ingressService := service.NewIngressService(store)
	// Replaced avatars are deleted from the media service when it is configured (MEDIA_GRPC_ADDR).
	mediaClient, err := media.NewClient(os.Getenv("MEDIA_GRPC_ADDR"), os.Getenv("MEDIA_INTERNAL_TOKEN"))
	if err != nil {
		return err
	}
	defer mediaClient.Close()
	if os.Getenv("MEDIA_GRPC_ADDR") != "" {
		ingressService.WithMedia(mediaClient)
	}
	deliveryStore := repository.NewDeliveryRepository(db)
	deliveries := service.NewDeliveryService(deliveryStore)
	views := repository.NewConversationViewRepository(db)
	projector := service.NewConversationProjector(views)
	// Realtime hints are optional: without REDIS_ADDR the process still projects, clients just don't get pushes.
	// REDIS_PASSWORD and REDIS_TLS* optionally add AUTH and TLS.
	if os.Getenv(cache.EnvRedisAddr) != "" {
		settings, err := cache.RedisSettingsFromEnv(os.Getenv)
		if err != nil {
			return err
		}
		bus, err := cache.NewRealtimeBusForSettings(settings)
		if err != nil {
			return err
		}
		defer bus.Close()
		projector.WithPublisher(bus)
		ingressService.WithPublisher(bus)
		deliveries.WithPublisher(bus)
	}
	consumers := []struct {
		group, topic string
		quarantine   func(context.Context, string, string) error
		apply        func([]byte) (bool, func() *apperrors.Error)
	}{
		{"hexta-api-ingress-v1", messaging.MessageReceivedTopic, store.Quarantine, func(value []byte) (bool, func() *apperrors.Error) {
			var e messaging.MessageReceived
			if json.Unmarshal(value, &e) != nil || e.Validate() != nil {
				return false, nil
			}
			return true, func() *apperrors.Error { return ingressService.Consume(ctx, e) }
		}},
		{"hexta-api-outbound-result-v1", delivery.SendCompletedTopic, deliveryStore.Quarantine, func(value []byte) (bool, func() *apperrors.Error) {
			var e delivery.SendCompleted
			if json.Unmarshal(value, &e) != nil || e.Validate() != nil {
				return false, nil
			}
			return true, func() *apperrors.Error { return deliveries.ConsumeResult(ctx, e) }
		}},
		{"hexta-api-conversation-view-v1", messaging.ConversationChangedTopic, views.Quarantine, func(value []byte) (bool, func() *apperrors.Error) {
			tenant, change, ok := projector.Decode(value)
			if !ok {
				return false, nil
			}
			if change == nil {
				return true, func() *apperrors.Error { return nil }
			}
			return true, func() *apperrors.Error { return projector.Project(ctx, tenant, *change) }
		}},
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make(chan error, len(consumers))
	for _, c := range consumers {
		go func() {
			reader := kafkatransport.NewTopicReader(brokers, c.group, c.topic, kafkatransport.WithSecurity(security))
			defer reader.Close()
			errs <- consumeTopic(ctx, reader, c.quarantine, c.apply)
		}()
	}
	err = <-errs
	cancel()
	for i := 1; i < len(consumers); i++ {
		<-errs
	}
	return err
}

// consumeTopic commits each offset only after its durable mutation; malformed envelopes are quarantined by hash.
func consumeTopic(ctx context.Context, reader *kafka.Reader, quarantine func(context.Context, string, string) error, apply func([]byte) (bool, func() *apperrors.Error)) error {
	for {
		m, err := reader.FetchMessage(ctx)
		if err != nil {
			return err
		}
		valid, run := apply(m.Value)
		if !valid {
			if err := quarantine(ctx, events.Hash(string(m.Value)), "invalid_envelope"); err != nil {
				return errors.New("quarantine unavailable")
			}
			if err := reader.CommitMessages(ctx, m); err != nil {
				return err
			}
			continue
		}
		for {
			if run() == nil {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}
		if err = reader.CommitMessages(ctx, m); err != nil {
			return err
		}
	}
}

package bootstrap

import (
	"context"
	"encoding/json"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/channels"
	"github.com/TruongHoang2004/Hexta/packages/shared/kafkatransport"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"go.uber.org/zap"
)

// PublishingChannelGroup is the consumer group of the publishing service on hexta.channels.events.v1.
const PublishingChannelGroup = "hexta-publishing-channels-v1"

// decodeChannelChanged opens a channel.changed envelope. It reports false for anything that is not a valid event of
// the current schema, which the consumer skips instead of retrying forever.
func decodeChannelChanged(value []byte) (channels.ChannelChanged, bool) {
	var envelope events.Envelope
	if json.Unmarshal(value, &envelope) != nil || envelope.SchemaVersion != events.EnvelopeSchemaVersion || envelope.EventType != channels.ChannelChangedEventType {
		return channels.ChannelChanged{}, false
	}
	var event channels.ChannelChanged
	if json.Unmarshal(envelope.Data, &event) != nil || event.Validate() != nil || event.TenantID != envelope.TenantID {
		return channels.ChannelChanged{}, false
	}
	return event, true
}

// RunPublishingChannelConsumer keeps publishing_channel_refs in step with the core channel registry until ctx ends.
// An offset is committed only after the snapshot is stored (or ignored as stale); an invalid message is logged by hash
// only and skipped, so one bad event cannot block the partition.
func RunPublishingChannelConsumer(ctx context.Context, brokers []string, security kafkatransport.Security, refs *repository.PublishingChannelRefRepository, logger *zap.SugaredLogger) error {
	reader := kafkatransport.NewTopicReader(brokers, PublishingChannelGroup, channels.ChannelChangedTopic, kafkatransport.WithSecurity(security))
	defer reader.Close()
	skip := func(_ context.Context, hash, reason string) error {
		logger.Warnw("Skipped an invalid channel event", "hash", hash, "reason", reason)
		return nil
	}
	return consumeTopic(ctx, reader, skip, func(value []byte) (bool, func() *apperrors.Error) {
		event, ok := decodeChannelChanged(value)
		if !ok {
			return false, nil
		}
		return true, func() *apperrors.Error {
			_, failure := refs.Apply(ctx, event)
			return failure
		}
	})
}

package bootstrap

import (
	"context"
	"errors"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/segmentio/kafka-go"
)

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

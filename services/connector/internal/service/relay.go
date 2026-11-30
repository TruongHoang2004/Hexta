package service

import (
	"context"
	"encoding/json"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
)

type Publisher interface {
	Publish(context.Context, string, []byte) error
}

// Publish validates one outbox payload and publishes it under its conversation key. names (optional) adds the
// customer's display name to a Facebook inbound event before publication; see SenderNames for why the lookup lives
// here. A lookup failure never fails or drops the event: it is published as stored.
func Publish(ctx context.Context, p Publisher, names *SenderNames, payload []byte) error {
	var e messaging.MessageReceived
	if err := json.Unmarshal(payload, &e); err != nil {
		return err
	}
	if err := e.Validate(); err != nil {
		return err
	}
	if enriched := names.Enrich(ctx, e); enriched.SenderName != e.SenderName && enriched.Validate() == nil {
		if b, err := json.Marshal(enriched); err == nil {
			payload = b
		}
	}
	return p.Publish(ctx, e.Key(), payload)
}

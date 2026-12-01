package service

import (
	"context"
	"encoding/json"
)

type Publisher interface {
	Publish(context.Context, string, []byte) error
}

// Publish validates one outbox payload and publishes it under its conversation key. names (optional) adds the
// customer's display name to a Facebook inbound event before publication; see SenderNames for why the lookup lives
// here. media (optional) registers the message's attachments and the sender's avatar with the media service; see
// InboundMedia. A lookup or registration failure never fails or drops the event: it is published with what succeeded,
// down to the event as stored.
//
// The published bytes never contain the connector-private sealed references: a payload that carries them is always
// re-marshaled as a plain MessageReceived. A payload without them that gains nothing is published byte for byte.
func Publish(ctx context.Context, p Publisher, names *SenderNames, media *InboundMedia, payload []byte) error {
	var stored OutboxPayload
	if err := json.Unmarshal(payload, &stored); err != nil {
		return err
	}
	e := stored.MessageReceived
	if err := e.Validate(); err != nil {
		return err
	}
	out := e
	enriched, picture := names.EnrichProfile(ctx, e)
	if enriched.SenderName != e.SenderName && enriched.Validate() == nil {
		out = enriched
	}
	if withMedia := media.Enrich(ctx, out, stored.ConnectorMedia, picture); len(withMedia.Media) > 0 || withMedia.SenderAvatarMediaID != out.SenderAvatarMediaID {
		// An enriched event that fails validation is published without the media fields.
		if withMedia.Validate() == nil {
			out = withMedia
		}
	}
	changed := out.SenderName != e.SenderName || len(out.Media) != len(e.Media) || out.SenderAvatarMediaID != e.SenderAvatarMediaID
	if changed || stored.ConnectorMedia != nil {
		b, err := json.Marshal(out)
		if err != nil {
			return err
		}
		payload = b
	}
	return p.Publish(ctx, e.Key(), payload)
}

package service

import (
	"encoding/json"
	"errors"

	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/services/connector/internal/plugin"
)

// ConnectorMedia is the connector-private part of an inbound outbox row: the item's []plugin.RemoteMedia as JSON,
// sealed with the connector credential key and bound to the message by MediaAD. It is never published.
type ConnectorMedia struct {
	Ciphertext []byte `json:"ciphertext"`
	KeyVersion int    `json:"key_version"`
}

// OutboxPayload is the stored shape of connector.events.payload: the MessageReceived JSON plus, for a message with
// registrable attachments, the sealed remote references. A payload written before media support has no
// connector_media and decodes unchanged. The relay publishes only the embedded MessageReceived.
type OutboxPayload struct {
	messaging.MessageReceived
	ConnectorMedia *ConnectorMedia `json:"connector_media,omitempty"`
}

// MarshalOutbox returns the outbox payload of an accepted event. Only sealed references are stored; plaintext
// plugin.Item.Media is never read here.
func MarshalOutbox(e messaging.MessageReceived, sealed *plugin.SealedMedia) ([]byte, error) {
	p := OutboxPayload{MessageReceived: e}
	if sealed != nil && len(sealed.Ciphertext) > 0 {
		p.ConnectorMedia = &ConnectorMedia{Ciphertext: sealed.Ciphertext, KeyVersion: sealed.KeyVersion}
	}
	return json.Marshal(p)
}

// MediaAD binds sealed remote references to one provider message, so a ciphertext copied to another row fails to
// open. The fields are set by the plugin and the inbound service before Accept and travel unchanged in the payload.
func MediaAD(platform, accountID, sourceIdentity string) []byte {
	return []byte(events.Hash("inbound-media", platform, accountID, sourceIdentity))
}

// sealMedia replaces each item's plaintext remote references with their sealed form. Without a sealer, for a
// quarantined item, or when sealing fails, the references are dropped and the message keeps its placeholders.
func (s *InboundService) sealMedia(items []plugin.Item) {
	for i := range items {
		refs := items[i].Media
		items[i].Media, items[i].SealedMedia = nil, nil
		if s.Sealer == nil || len(refs) == 0 || items[i].Reason != "" {
			continue
		}
		plain, err := json.Marshal(refs)
		if err != nil {
			continue
		}
		e := items[i].Event
		sealed, err := s.Sealer.Seal(plain, MediaAD(e.Platform, e.AccountID, e.SourceIdentity))
		if err != nil {
			continue
		}
		items[i].SealedMedia = &plugin.SealedMedia{Ciphertext: sealed, KeyVersion: s.KeyVersion}
	}
}

// openMedia returns the remote references sealed in an outbox payload, checked against the event: ascending
// distinct indexes within its placeholders, a stored kind, and the reference field of its platform.
func openMedia(sealer Sealer, sealed *ConnectorMedia, e messaging.MessageReceived) ([]plugin.RemoteMedia, error) {
	if sealer == nil {
		return nil, errors.New("media sealing not configured")
	}
	plain, err := sealer.Open(sealed.Ciphertext, sealed.KeyVersion, MediaAD(e.Platform, e.AccountID, e.SourceIdentity))
	if err != nil {
		return nil, err
	}
	var refs []plugin.RemoteMedia
	if err := json.Unmarshal(plain, &refs); err != nil {
		return nil, errors.New("invalid media references")
	}
	last := -1
	for _, r := range refs {
		ok := r.Index > last && r.Index < len(e.UnsupportedMedia) && messaging.StoredMediaKinds[r.Kind]
		switch e.Platform {
		case events.PlatformTelegram:
			ok = ok && r.FileID != ""
		default:
			ok = ok && r.URL != ""
		}
		if !ok {
			return nil, errors.New("invalid media references")
		}
		last = r.Index
	}
	return refs, nil
}

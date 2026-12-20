package service

import (
	"context"
	"encoding/json"
	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"github.com/TruongHoang2004/Hexta/packages/shared/events/messaging"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"

	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

// ConversationProjector keeps the conversation read model current from messaging.conversation.changed events.
type ConversationProjector struct {
	store     repository.ConversationViewStore
	publisher RealtimePublisher
}

func NewConversationProjector(store repository.ConversationViewStore) *ConversationProjector {
	return &ConversationProjector{store: store}
}

// WithPublisher announces each applied change to connected clients. Publishing happens only after the read model
// is updated, so a client that refetches on the hint sees the change.
func (p *ConversationProjector) WithPublisher(publisher RealtimePublisher) *ConversationProjector {
	p.publisher = publisher
	return p
}

// Decode validates a topic value. ok=false means the envelope is malformed and must be quarantined; a nil change
// with ok=true is an event this consumer deliberately ignores: an unknown type, a newer schema version, or a snapshot
// written before EPIC-013 R4 (it names no agent and no thread state, and its thread was deleted by the reset).
func (p *ConversationProjector) Decode(value []byte) (tenant string, change *messaging.ConversationChanged, ok bool) {
	var env events.Envelope
	if json.Unmarshal(value, &env) != nil {
		return "", nil, false
	}
	if env.EventType != model.DomainEventConversationChanged || env.SchemaVersion != events.EnvelopeSchemaVersion {
		return "", nil, env.EventType != "" && env.SchemaVersion >= 1
	}
	var data messaging.ConversationChanged
	if json.Unmarshal(env.Data, &data) != nil {
		return "", nil, false
	}
	if data.LegacyShape() {
		return "", nil, true
	}
	ids := []string{env.TenantID, data.ThreadID, data.AgentID}
	if data.Session != nil {
		ids = append(ids, data.Session.TurnID)
	}
	for _, id := range ids {
		if _, err := uuid.Parse(id); err != nil {
			return "", nil, false
		}
	}
	if data.Validate() != nil || data.ThreadID != env.AggregateID {
		return "", nil, false
	}
	return env.TenantID, &data, true
}

// Project applies one decoded change; failures are retried by the consumer and never skip the offset. A change whose
// thread does not exist is dropped by the store, not retried.
func (p *ConversationProjector) Project(ctx context.Context, tenant string, change messaging.ConversationChanged) *apperrors.Error {
	if err := p.store.Apply(ctx, tenant, change); err != nil {
		return err
	}
	if p.publisher != nil {
		// Best effort: clients resynchronize on reconnect, so a lost hint must not block the offset.
		_ = p.publisher.Publish(ctx, tenant, types.RealtimeHint{ThreadID: change.ThreadID, Reason: types.RealtimeConversationChanged})
	}
	return nil
}

package service

import (
	"context"
	"encoding/json"
	"github.com/TruongHoang2004/Hexta/packages/shared/events"
	"strconv"
	"strings"
	"time"

	"github.com/TruongHoang2004/Hexta/packages/shared/events/delivery"
	apperrors "github.com/TruongHoang2004/Hexta/packages/shared/pkg/errors"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/model"
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository"
	"github.com/google/uuid"
)

type MessagingCommandService struct {
	repo      repository.MessagingStore
	publisher RealtimePublisher
	media     MediaCatalog
}

func NewMessagingCommandService(repo repository.MessagingStore) *MessagingCommandService {
	return &MessagingCommandService{repo: repo}
}

// WithPublisher pushes every newly stored message to connected clients after its transaction commits.
func (s *MessagingCommandService) WithPublisher(publisher RealtimePublisher) *MessagingCommandService {
	s.publisher = publisher
	return s
}

// announce publishes a committed, newly created message. Replays and failed transactions announce nothing, and
// a publish failure never affects the command: clients repair gaps by refetching on reconnect.
func (s *MessagingCommandService) announce(ctx context.Context, message *types.MessagingMessage, fresh bool, err *apperrors.Error) {
	if s.publisher == nil || err != nil || !fresh || message == nil {
		return
	}
	_ = s.publisher.Publish(ctx, message.TenantID, types.RealtimeHint{ThreadID: message.ThreadID, Reason: types.RealtimeMessageCreated, Message: message})
}
func (s *MessagingCommandService) authorized(ctx context.Context, tenant, actor string, fn func(repository.MessagingStore, bool) *apperrors.Error) *apperrors.Error {
	if actor == "" {
		return apperrors.ErrUnauthorized(ctx)
	}
	if _, err := uuid.Parse(tenant); err != nil {
		return apperrors.ErrBadRequest(ctx).SetDetail("valid tenant ID required")
	}
	return s.repo.Within(ctx, func(r repository.MessagingStore) *apperrors.Error {
		scope, err := r.Scope(ctx, tenant, actor)
		if err != nil {
			return err
		}
		if !scope.Active || !scope.Member {
			return apperrors.ErrForbidden(ctx).SetDetail("active tenant membership required")
		}
		return fn(r, scope.Owner)
	})
}
func (s *MessagingCommandService) Inbound(ctx context.Context, tenant, actor string, input types.MessagingInbound) (*types.MessagingMessage, *apperrors.Error) {
	input.ExternalKey = strings.TrimSpace(input.ExternalKey)
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	input.Body = strings.TrimSpace(input.Body)
	if types.ChannelThreadPlatform(input.ExternalKey) != "" || !messagingText(input.ExternalKey, 120) || !messagingText(input.DisplayName, 120) || !messagingText(input.Body, 4000) {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("external_key/display_name (1–120) and body (1–4000) required")
	}
	if err := messagingKey(ctx, input.RequestKey); err != nil {
		return nil, err
	}
	hash := messagingHash(struct {
		Actor string
		Input types.MessagingInbound
	}{actor, input})
	var result *types.MessagingMessage
	fresh := false
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, _ bool) *apperrors.Error {
		now := time.Now().UTC()
		thread, err := r.UpsertThread(ctx, types.MessagingThread{ID: messagingID(), TenantID: tenant, ExternalKey: input.ExternalKey, DisplayName: input.DisplayName, CreatedAt: now, UpdatedAt: now})
		if err != nil {
			return err
		}
		old, err := r.MessageByKey(ctx, tenant, input.RequestKey)
		if err != nil {
			return err
		}
		if old != nil {
			if old.RequestHash != hash {
				return apperrors.ErrConflict(ctx, "request key", "already used for different input")
			}
			result = old
			return nil
		}
		turn, err := r.LatestTurn(ctx, tenant, thread.ID)
		if err != nil {
			return err
		}
		// Simulated input is always new at processing time, so a closed latest turn opens a new unassigned turn.
		create := types.InboundPlacement(turn, now, now) != types.InboundAppend
		if create {
			routing, err := r.ThreadRouting(ctx, tenant, thread.ID)
			if err != nil {
				return err
			}
			turn = &types.MessagingTurn{ID: messagingID(), TenantID: tenant, ThreadID: thread.ID, Lifecycle: types.TurnOpen, ControlGeneration: 1}
			routeNewTurn(turn, routing)
		} else if err := botIntake(ctx, r, turn, now); err != nil {
			return err
		}
		turn.ContextRevision++
		turn.Version++
		turn.LastActivityAt = now
		if err := r.SaveTurn(ctx, *turn, create); err != nil {
			return err
		}
		result = &types.MessagingMessage{ID: messagingID(), TenantID: tenant, ThreadID: thread.ID, TurnID: turn.ID, Direction: "inbound", ActorID: actor, Body: input.Body, RequestKey: input.RequestKey, RequestHash: hash, Status: "simulated", CreatedAt: now}
		if err := r.InsertMessage(ctx, *result); err != nil {
			return err
		}
		fresh = true
		if _, err := enqueueBotRouting(ctx, r, *turn, *result, "", now); err != nil {
			return err
		}
		thread.UpdatedAt = now
		if err := r.SaveThread(ctx, *thread); err != nil {
			return err
		}
		return r.Audit(ctx, tenant, actor, "messaging.simulated_inbound", "messaging_thread", thread.ID, map[string]string{"message_id": result.ID})
	})
	s.announce(ctx, result, fresh, err)
	return result, err
}

// lockedTurn uses the thread as the shared gate for input, ownership and reply commands.
func messagingLockedTurn(ctx context.Context, r repository.MessagingStore, tenant, id string) (*types.MessagingTurn, *apperrors.Error) {
	turn, err := r.Turn(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	if _, err := r.Thread(ctx, tenant, turn.ThreadID, true); err != nil {
		return nil, err
	}
	return r.Turn(ctx, tenant, id)
}

// Command runs a legacy turn command as a thin wrapper over the agent actions (P5): claim = transfer to the caller,
// assign = transfer to the member's agent (or back to the queue), handoff = transfer to the team queue with the
// reason, return-to-bot = transfer to the bot, resolve unchanged. It keeps the legacy contract exactly: the caller's
// expected_version, the owner check and target membership lock before the thread lock, and the legacy conflict error.
func (s *MessagingCommandService) Command(ctx context.Context, tenant, actor, id, action string, input types.MessagingCommand) (*types.MessagingTurn, *apperrors.Error) {
	if input.ExpectedVersion < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("positive expected_version required")
	}
	var act turnAction
	switch action {
	case "claim":
		act.target.kind = transferClaim
	case "assign":
		act.target = transferTarget{kind: transferMember, member: input.AssigneeID}
		if input.AssigneeID == nil {
			act.target.kind = transferUnassign
		}
	case "handoff":
		if !handoffReasons[input.Reason] {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("valid handoff reason required")
		}
		act.target = transferTarget{kind: transferTeam, reason: input.Reason}
	case "return-to-bot":
		act.target.kind = transferBot
	case "resolve":
		act.resolve = true
	default:
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("unsupported conversation command")
	}
	// The audit keeps recording the request's reason for every command, as before.
	act.target.reason = input.Reason
	var result *types.MessagingTurn
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, owner bool) *apperrors.Error {
		// Lock target membership before the thread, consistent with actor membership checks.
		if action == "assign" {
			if !owner {
				return apperrors.ErrForbidden(ctx).SetDetail("tenant owner required")
			}
			if input.AssigneeID != nil {
				exists, err := r.MemberExists(ctx, tenant, *input.AssigneeID)
				if err != nil {
					return err
				}
				if !exists {
					return apperrors.ErrBadRequest(ctx).SetDetail("assignee must be a current tenant member")
				}
			}
		}
		turn, err := messagingLockedTurn(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		if turn.Lifecycle != "open" || turn.Version != input.ExpectedVersion {
			return apperrors.ErrConflict(ctx, "turn", "changed; refresh before retrying")
		}
		if err := applyTurnAction(ctx, r, turnCaller{member: actor, owner: owner}, turn, act); err != nil {
			return err
		}
		result = turn
		return nil
	})
	return result, err
}
func (s *MessagingCommandService) SendSimulation(ctx context.Context, tenant, actor, id string, input types.MessagingCommand) (*types.MessagingMessage, *apperrors.Error) {
	input.Body = strings.TrimSpace(input.Body)
	if !messagingText(input.Body, 4000) || input.ExpectedVersion < 1 || input.ContextRevision < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("body (1–4000) and positive version/context required")
	}
	if err := messagingKey(ctx, input.RequestKey); err != nil {
		return nil, err
	}
	// Keep the original serialized command shape: adding handoff-only fields
	// must not invalidate request hashes for previously saved simulated replies.
	type replyFingerprint struct {
		ExpectedVersion, ContextRevision int64
		AssigneeID                       *string
		Body, RequestKey                 string
	}
	hash := messagingHash(struct {
		Actor, Turn string
		Input       replyFingerprint
	}{actor, id, replyFingerprint{input.ExpectedVersion, input.ContextRevision, input.AssigneeID, input.Body, input.RequestKey}})
	var result *types.MessagingMessage
	fresh := false
	err := s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, _ bool) *apperrors.Error {
		turn, err := messagingLockedTurn(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		source, sourceErr := r.Thread(ctx, tenant, turn.ThreadID, false)
		if sourceErr != nil {
			return sourceErr
		}
		if types.ChannelThreadPlatform(source.ExternalKey) != "" {
			return apperrors.ErrForbidden(ctx).SetDetail("real channel conversations must use channel send")
		}
		if turn.AssigneeID == nil || *turn.AssigneeID != actor || turn.HandlingState() != "STAFF_ACTIVE" {
			return apperrors.ErrForbidden(ctx).SetDetail("only the assigned sale under sales control may reply")
		}
		old, err := r.MessageByKey(ctx, tenant, input.RequestKey)
		if err != nil {
			return err
		}
		if old != nil {
			if old.RequestHash != hash {
				return apperrors.ErrConflict(ctx, "request key", "already used for different input")
			}
			result = old
			return nil
		}
		if turn.Lifecycle != "open" || turn.Version != input.ExpectedVersion || turn.ContextRevision != input.ContextRevision {
			return apperrors.ErrConflict(ctx, "turn", "new activity or ownership change; refresh and review before replying")
		}
		now := time.Now().UTC()
		result = &types.MessagingMessage{ID: messagingID(), TenantID: tenant, ThreadID: turn.ThreadID, TurnID: id, Direction: "outbound", ActorID: actor, Body: input.Body, RequestKey: input.RequestKey, RequestHash: hash, Status: "simulated", CreatedAt: now}
		if err := r.InsertMessage(ctx, *result); err != nil {
			return err
		}
		fresh = true
		// A simulated reply has no delivery step, so it is a confirmed send and counts as activity.
		turn.Version++
		turn.ContextRevision++
		turn.LastActivityAt = now
		if err := r.SaveTurn(ctx, *turn, false); err != nil {
			return err
		}
		thread, err := r.Thread(ctx, tenant, turn.ThreadID, false)
		if err != nil {
			return err
		}
		thread.UpdatedAt = now
		if err := r.SaveThread(ctx, *thread); err != nil {
			return err
		}
		return r.Audit(ctx, tenant, actor, "messaging.simulated_reply", "messaging_turn", id, map[string]string{"message_id": result.ID})
	})
	s.announce(ctx, result, fresh, err)
	return result, err
}

const outboundIntentTTL = 10 * time.Minute

// SendChannel records an authorized real-channel reply and its single-attempt delivery intent in one transaction.
// The connector performs the provider call later; this request never calls Meta and never retries.
//
// Attachments are the actor's ready uploads on this turn. Each is sent as its own message with its own intent (one
// provider call per intent), in the given order, followed by the text message when there is text. The first message
// carries client_message_id and is the result; the others use keys derived from it, so a retry is idempotent.
//
// It is the legacy route over the same send as the agent action send (SendTurnMessage), keeping its context revision
// check and conflict error.
func (s *MessagingCommandService) SendChannel(ctx context.Context, tenant, actor, id string, input types.ChannelSendInput) (*types.MessagingMessage, *apperrors.Error) {
	if input.ExpectedVersion < 1 || input.ContextRevision < 1 {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("text (1–2000) or 1–10 distinct attachment IDs, and positive version/context required")
	}
	return s.sendChannel(ctx, tenant, actor, id, input, false)
}

// sendChannel is the one channel send. An agent action (agentAction true) acts as the caller's active human agent
// and checks only the turn version (turn version conflict); the legacy route also checks the context revision and
// keeps its conflict error. Both replay a known client_message_id before the freshness check.
func (s *MessagingCommandService) sendChannel(ctx context.Context, tenant, actor, id string, input types.ChannelSendInput, agentAction bool) (*types.MessagingMessage, *apperrors.Error) {
	input.Text = strings.TrimSpace(input.Text)
	ids, ok := attachmentIDs(input.Attachments)
	hasText := input.Text != ""
	if !ok || (!hasText && len(ids) == 0) || (hasText && !messagingText(input.Text, delivery.MaxTextRunes)) {
		if agentAction {
			return nil, apperrors.ErrBadRequest(ctx).SetDetail("text (1–2000) or 1–10 distinct attachment IDs required")
		}
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("text (1–2000) or 1–10 distinct attachment IDs, and positive version/context required")
	}
	if _, err := uuid.Parse(input.ClientMessageID); err != nil {
		return nil, apperrors.ErrBadRequest(ctx).SetDetail("client_message_id must be a UUID")
	}
	// A text-only send keeps its original hash, so a retry spanning this change still matches.
	hash := messagingHash(struct{ Actor, Turn, Text string }{actor, id, input.Text})
	if len(ids) > 0 {
		hash = messagingHash(struct {
			Actor, Turn, Text string
			Attachments       []string
		}{actor, id, input.Text, ids})
	}
	var attachments []types.MessageAttachment
	if len(ids) > 0 {
		var err *apperrors.Error
		if attachments, err = s.readyAttachments(ctx, tenant, actor, id, ids); err != nil {
			return nil, err
		}
	}
	var result *types.MessagingMessage
	var sent []*types.MessagingMessage
	fresh := false
	send := func(r repository.MessagingStore, caller turnCaller) *apperrors.Error {
		turn, err := messagingLockedTurn(ctx, r, tenant, id)
		if err != nil {
			return err
		}
		thread, err := r.Thread(ctx, tenant, turn.ThreadID, false)
		if err != nil {
			return err
		}
		if thread.ConnectionID == "" || thread.RecipientID == "" {
			return apperrors.ErrConflict(ctx, "conversation", "has no connected channel")
		}
		if err := authorizeTurnAction(ctx, caller, turn, turnActionSend, transferTarget{}); err != nil {
			return err
		}
		old, err := r.MessageByKey(ctx, tenant, input.ClientMessageID)
		if err != nil {
			return err
		}
		if old != nil {
			if old.RequestHash != hash {
				return apperrors.ErrConflict(ctx, "client message ID", "already used for different input")
			}
			result = old
			return nil
		}
		if agentAction {
			if err := checkActionTurn(ctx, turn, input.ExpectedVersion); err != nil {
				return err
			}
		} else if turn.Lifecycle != "open" || turn.Version != input.ExpectedVersion || turn.ContextRevision != input.ContextRevision {
			return apperrors.ErrConflict(ctx, "turn", "new activity or ownership change; refresh and review before replying")
		}
		conn, err := r.SendConnection(ctx, tenant, thread.ConnectionID)
		if err != nil {
			return err
		}
		if conn.Status != types.ChannelStatusActive || !conn.Enabled {
			return apperrors.ErrConflict(ctx, conn.Platform+" connection", "is "+conn.Status+"; sending is unavailable")
		}
		now := time.Now().UTC()
		parts := make([]outboundPart, 0, len(attachments)+1)
		for i := range attachments {
			parts = append(parts, outboundPart{Attachment: &attachments[i]})
		}
		if hasText {
			parts = append(parts, outboundPart{Text: input.Text})
		}
		var intentID string
		for i, part := range parts {
			key := input.ClientMessageID
			if i > 0 {
				key = uuid.NewSHA1(uuid.MustParse(input.ClientMessageID), []byte("part:"+strconv.Itoa(i))).String()
			}
			message, partIntent, err := enqueueChannelMessage(ctx, r, *conn, *thread, id, actor, part, key, hash, now)
			if err != nil {
				return err
			}
			sent = append(sent, message)
			if i == 0 {
				result, intentID = message, partIntent
			}
		}
		fresh = true
		// A pending channel send is not activity: the turn's inactivity clock advances only when the connector
		// confirms it was sent (DeliveryService). Failed and unknown outcomes never count.
		turn.Version++
		turn.ContextRevision++
		if err := r.SaveTurn(ctx, *turn, false); err != nil {
			return err
		}
		thread.UpdatedAt = now
		if err := r.SaveThread(ctx, *thread); err != nil {
			return err
		}
		audit := map[string]string{"message_id": result.ID, "intent_id": intentID, "parts": strconv.Itoa(len(parts))}
		if caller.agent != nil {
			audit["via"], audit["agent_id"] = "agent_action", caller.agent.ID
		}
		return r.Audit(ctx, tenant, actor, "messaging.channel_reply", "messaging_turn", id, audit)
	}
	var err *apperrors.Error
	if agentAction {
		err = s.agentAction(ctx, tenant, actor, send)
	} else {
		err = s.authorized(ctx, tenant, actor, func(r repository.MessagingStore, owner bool) *apperrors.Error {
			return send(r, turnCaller{member: actor, owner: owner})
		})
	}
	// A replay (fresh false, nothing sent) returns the original first message without announcing it again.
	for _, message := range sent {
		s.announce(ctx, message, fresh, err)
	}
	return result, err
}

// outboundPart is one provider message: text, or one attachment without text.
type outboundPart struct {
	Text       string
	Attachment *types.MessageAttachment
}

// enqueueChannelReply records an outbound channel message with its single-attempt delivery intent and outbox event.
// It is the one outbound pipeline for staff replies, proposal sends and bot automatic sends; the caller has locked
// the thread, authorized the sender and checked that conn is active.
func enqueueChannelReply(ctx context.Context, r repository.MessagingStore, conn types.ChannelConnection, thread types.MessagingThread, turnID, actor, text, key, hash string, now time.Time) (*types.MessagingMessage, string, *apperrors.Error) {
	return enqueueChannelMessage(ctx, r, conn, thread, turnID, actor, outboundPart{Text: text}, key, hash, now)
}

// enqueueChannelMessage records one outbound part (text, or one attachment as a media message) with its intent.
func enqueueChannelMessage(ctx context.Context, r repository.MessagingStore, conn types.ChannelConnection, thread types.MessagingThread, turnID, actor string, part outboundPart, key, hash string, now time.Time) (*types.MessagingMessage, string, *apperrors.Error) {
	tenant := thread.TenantID
	message := &types.MessagingMessage{ID: messagingID(), TenantID: tenant, ThreadID: thread.ID, TurnID: turnID, Direction: "outbound", ActorID: actor, Body: part.Text, RequestKey: key, RequestHash: hash, Status: "channel", CreatedAt: now, ContentType: types.ContentText, DeliveryStatus: types.DeliverySending}
	var attachment *delivery.OutboundAttachment
	if part.Attachment != nil {
		message.ContentType, message.MediaKinds = types.ContentMedia, []string{part.Attachment.Kind}
		message.Attachments = []types.MessageAttachment{*part.Attachment}
		attachment = &delivery.OutboundAttachment{MediaID: part.Attachment.MediaID, Kind: part.Attachment.Kind}
	}
	if err := r.InsertMessage(ctx, *message); err != nil {
		return nil, "", err
	}
	intent := types.OutboundIntent{ID: messagingID(), TenantID: tenant, ConnectionID: conn.ID, MessageID: message.ID, ClientMessageID: key, RequestHash: hash, RecipientID: thread.RecipientID, Status: types.IntentPending, CreatedAt: now, UpdatedAt: now}
	attempt := types.OutboundAttempt{ID: messagingID(), TenantID: tenant, IntentID: intent.ID, Status: types.IntentPending, ConnectionVersion: conn.Version, CreatedAt: now}
	meta := events.Meta{EventID: uuid.NewString(), CorrelationID: message.ID, TenantID: tenant, OccurredAt: now}
	payload, _ := json.Marshal(delivery.SendRequested{Meta: meta, IntentID: intent.ID, AttemptID: attempt.ID, ConnectionID: conn.ID, ConnectionVersion: conn.Version, Platform: conn.Platform, AccountID: conn.AccountID, RecipientID: thread.RecipientID, Text: part.Text, Attachment: attachment, ExpiresAt: now.Add(outboundIntentTTL)})
	event := &model.DomainEvent{ID: meta.EventID, TenantID: tenant, EventType: model.DomainEventOutboundIntent, AggregateID: intent.ID, Payload: string(payload), State: model.DomainEventStatePending}
	if err := r.InsertOutbound(ctx, intent, attempt, event); err != nil {
		return nil, "", err
	}
	return message, intent.ID, nil
}

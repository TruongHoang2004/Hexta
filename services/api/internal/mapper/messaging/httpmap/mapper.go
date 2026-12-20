package httpmap

import (
	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	replymap "github.com/TruongHoang2004/Hexta/services/api/internal/mapper/reply/httpmap"
	"github.com/TruongHoang2004/Hexta/services/api/internal/present/http/dto"
)

func Thread(value types.MessagingThread) dto.MessagingThread {
	return dto.MessagingThread{ID: value.ID, DisplayName: value.DisplayName, ExternalKey: value.ExternalKey, ConnectionID: value.ConnectionID, AvatarURL: value.AvatarURL,
		AgentID: value.AgentID, State: value.State, Version: value.Version, WaitingSince: value.WaitingSince, WaitingReason: value.WaitingReason, LastSeq: value.LastSeq,
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}
func Turn(value types.MessagingTurn) dto.MessagingTurn {
	result := dto.MessagingTurn{ID: value.ID, ThreadID: value.ThreadID, Lifecycle: value.Lifecycle, HandlerKind: value.HandlerKind, CustomerIntent: value.CustomerIntent,
		ContextRevision: value.ContextRevision, Version: value.Version, LastActivityAt: value.LastActivityAt, ClosedAt: value.ClosedAt, ReviewPending: value.ReviewPending,
		CloseCause: value.CloseCause, ClosedBy: value.ClosedBy, Outcome: value.Outcome, Note: value.Note, HandoffReason: value.HandoffReason,
		OpenedAt: value.OpenedAt, FirstSeq: value.FirstSeq, LastSeq: value.LastSeq}
	if value.HandlerMemberID != "" {
		member := value.HandlerMemberID
		result.HandlerMemberID = &member
	}
	return result
}
func Sessions(value types.MessagingSessionPage) dto.MessagingSessionPage {
	result := dto.MessagingSessionPage{Items: make([]dto.MessagingSession, len(value.Items)), NextCursor: value.NextCursor}
	for i, row := range value.Items {
		session := dto.MessagingSession{Turn: Turn(row.Turn), OpenedAt: row.Turn.OpenedAt, FirstSeq: row.Turn.FirstSeq, LastSeq: row.Turn.LastSeq, MessageCount: row.MessageCount, FirstMessageID: row.FirstMessageID, Orders: make([]dto.MessagingSessionOrder, len(row.Orders))}
		for j, order := range row.Orders {
			session.Orders[j] = dto.MessagingSessionOrder{ID: order.ID, OrderNumber: order.OrderNumber, Status: order.Status}
		}
		result.Items[i] = session
	}
	return result
}
func Summary(value types.MessagingSummary) dto.MessagingSummary {
	return dto.MessagingSummary{WaitingStaffCount: value.WaitingStaff, ReviewPendingCount: value.ReviewPending}
}
func Message(value types.MessagingMessage) dto.MessagingMessage {
	result := dto.MessagingMessage{ID: value.ID, ThreadID: value.ThreadID, ThreadSeq: value.ThreadSeq, Direction: value.Direction, ActorID: value.ActorID, Body: value.Body, Status: value.Status, CreatedAt: value.CreatedAt, ContentType: value.ContentType, DeliveryStatus: value.DeliveryStatus, DeliveryErrorReason: value.DeliveryErrorReason}
	if result.ContentType == "" {
		result.ContentType = types.ContentText
	}
	if value.ContentType == types.ContentUnsupportedMedia || value.ContentType == types.ContentMedia {
		result.PlaceholderMeta = &dto.PlaceholderMetaDTO{MediaKinds: append([]string{}, value.MediaKinds...)}
	}
	result.Attachments = make([]dto.MessageAttachment, len(value.Attachments))
	for i, attachment := range value.Attachments {
		result.Attachments[i] = Attachment(attachment)
	}
	return result
}

// Attachment maps one attachment. Unresolved media (a realtime push right after ingestion) reads as pending: the
// media service has just been asked to process it. URLs are mapped per kind.
func Attachment(value types.MessageAttachment) dto.MessageAttachment {
	result := dto.MessageAttachment{MediaID: value.MediaID, Kind: value.Kind, Status: types.MediaPending}
	if value.Media == nil {
		return result
	}
	media := value.Media
	result.Status, result.ContentType, result.SizeBytes, result.Filename = media.Status, media.ContentType, media.SizeBytes, media.Filename
	result.Width, result.Height, result.DurationMs = media.Width, media.Height, media.DurationMs
	if media.Status != types.MediaReady {
		return result
	}
	switch value.Kind {
	case "image":
		result.URL, result.ThumbURL = media.URLs[types.MediaVariantFull], media.URLs[types.MediaVariantThumb]
	case "video":
		result.URL, result.PosterURL = media.URLs[types.MediaVariantOriginal], media.URLs[types.MediaVariantPoster]
	default:
		result.URL = media.URLs[types.MediaVariantOriginal]
	}
	if result.URL != "" || result.ThumbURL != "" || result.PosterURL != "" {
		result.URLsExpireAt = media.URLsExpireAt
	}
	return result
}

func Conversation(value types.MessagingConversation) dto.MessagingConversation {
	result := dto.MessagingConversation{Thread: Thread(value.Thread), Source: "simulator"}
	if platform := types.ChannelThreadPlatform(value.Thread.ExternalKey); platform != "" {
		result.Source = platform
	}
	if value.Turn != nil {
		turn := Turn(*value.Turn)
		result.Turn = &turn
	}
	return result
}
func Page(value types.MessagingPage) dto.MessagingPage {
	result := dto.MessagingPage{Items: make([]dto.MessagingConversation, len(value.Items)), NextCursor: value.NextCursor}
	for i, row := range value.Items {
		result.Items[i] = Conversation(row)
	}
	return result
}
func Detail(value types.MessagingDetail) dto.MessagingDetail {
	result := dto.MessagingDetail{Conversation: Conversation(value.Conversation), Messages: make([]dto.MessagingMessage, len(value.Messages)), NextCursor: value.NextCursor, Proposals: replymap.Proposals(value.Proposals),
		Agent: ConversationAgent(value.Routing)}
	for i, row := range value.Messages {
		result.Messages[i] = Message(row)
	}
	return result
}

// ConversationAgent maps a conversation's agent with its current settings.
func ConversationAgent(value types.AgentRouting) dto.ConversationAgent {
	result := dto.ConversationAgent{ID: value.AgentID, Kind: value.AgentKind, Name: value.AgentName, TeamID: value.TeamID, IsDefault: value.Default, ReviewRequired: !value.AutoSend()}
	if value.BotAgentID != "" {
		bot := value.BotAgentID
		result.BotAgentID = &bot
	}
	return result
}

// DraftApproval maps an approved draft: the sent reply and the conversation after it.
func DraftApproval(value types.DraftApproval) dto.DraftApproval {
	turn := value.Turn
	conversation := types.MessagingConversation{Thread: value.Thread}
	if turn.ID != "" {
		conversation.Turn = &turn
	}
	return dto.DraftApproval{Message: Message(value.Message), Conversation: Conversation(conversation)}
}

func AttachmentUpload(value types.MediaUpload) dto.AttachmentUpload {
	headers := make(map[string]string, len(value.PutHeaders))
	for name, header := range value.PutHeaders {
		headers[name] = header
	}
	return dto.AttachmentUpload{MediaID: value.MediaID, Kind: value.Kind, PutURL: value.PutURL, PutHeaders: headers, ExpiresAt: value.ExpiresAt}
}

package persistencemap

import (
	"encoding/json"

	"github.com/TruongHoang2004/Hexta/services/api/internal/core/types"
	"github.com/TruongHoang2004/Hexta/services/api/internal/repository/messagingmodel"
)

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
func text(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

type placeholderMeta struct {
	MediaKinds []string `json:"media_kinds"`
}

func Thread(row messagingmodel.Thread) types.MessagingThread {
	return types.MessagingThread{ID: row.ID, TenantID: row.TenantID, ExternalKey: row.ExternalKey, DisplayName: row.DisplayName, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ConnectionID: text(row.ConnectionID), RecipientID: text(row.RecipientID), AvatarMediaID: text(row.AvatarMediaID), LastSeq: row.LastSeq,
		AgentID: row.AgentID, State: row.State, Version: row.Version, WaitingSince: row.WaitingSince, WaitingReason: text(row.WaitingReason)}
}

// ThreadRow maps a new thread; its state, version and waiting fields are not written from here (a thread starts idle
// at version 1).
func ThreadRow(value types.MessagingThread) messagingmodel.Thread {
	return messagingmodel.Thread{ID: value.ID, TenantID: value.TenantID, ExternalKey: value.ExternalKey, DisplayName: value.DisplayName, CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt, ConnectionID: optional(value.ConnectionID), RecipientID: optional(value.RecipientID), AvatarMediaID: optional(value.AvatarMediaID), AgentID: value.AgentID}
}
func Turn(row messagingmodel.Turn) types.MessagingTurn {
	return types.MessagingTurn{ID: row.ID, TenantID: row.TenantID, ThreadID: row.ThreadID, Lifecycle: row.Lifecycle, HandlerKind: row.HandlerKind, HandlerMemberID: text(row.HandlerMemberID),
		ContextRevision: row.ContextRevision, Version: row.Version, LastActivityAt: row.LastActivityAt, ClosedAt: row.ClosedAt, ReviewPending: row.ReviewPending,
		CloseCause: text(row.CloseCause), ClosedBy: text(row.ClosedBy), Outcome: text(row.Outcome), Note: text(row.Note), HandoffReason: text(row.HandoffReason),
		CustomerIntent: text(row.CustomerIntent), FirstSeq: row.FirstSeq, LastSeq: row.LastSeq, OpenedAt: row.OpenedAt}
}
func TurnRow(value types.MessagingTurn) messagingmodel.Turn {
	return messagingmodel.Turn{ID: value.ID, TenantID: value.TenantID, ThreadID: value.ThreadID, Lifecycle: value.Lifecycle, HandlerKind: value.HandlerKind, HandlerMemberID: optional(value.HandlerMemberID),
		ContextRevision: value.ContextRevision, Version: value.Version, LastActivityAt: value.LastActivityAt, ClosedAt: value.ClosedAt, ReviewPending: value.ReviewPending,
		CloseCause: optional(value.CloseCause), ClosedBy: optional(value.ClosedBy), Outcome: optional(value.Outcome), Note: optional(value.Note), HandoffReason: optional(value.HandoffReason),
		FirstSeq: value.FirstSeq, LastSeq: value.LastSeq, OpenedAt: value.OpenedAt}
}

// Message tolerates malformed placeholder metadata by dropping kinds; the content type still renders a placeholder.
func Message(row messagingmodel.Message) types.MessagingMessage {
	value := types.MessagingMessage{ID: row.ID, TenantID: row.TenantID, ThreadID: row.ThreadID, Direction: row.Direction, ActorID: row.ActorID, Body: row.Body, RequestKey: row.RequestKey, RequestHash: row.RequestHash, Status: row.Status, CreatedAt: row.CreatedAt, ContentType: row.ContentType, DeliveryStatus: row.DeliveryStatus, DeliveryErrorReason: text(row.DeliveryErrorReason), DraftState: row.DraftState, AuthorAgentID: text(row.AuthorAgentID)}
	if row.ThreadSeq != nil {
		value.ThreadSeq = *row.ThreadSeq
	}
	if value.DraftState == "" {
		value.DraftState = types.DraftNone
	}
	if row.CitedSourceIDs != "" {
		_ = json.Unmarshal([]byte(row.CitedSourceIDs), &value.CitedSourceIDs)
	}
	if row.PlaceholderMeta != nil {
		var meta placeholderMeta
		if json.Unmarshal([]byte(*row.PlaceholderMeta), &meta) == nil {
			value.MediaKinds = meta.MediaKinds
		}
	}
	return value
}
func MessageRow(value types.MessagingMessage) messagingmodel.Message {
	row := messagingmodel.Message{ID: value.ID, TenantID: value.TenantID, ThreadID: value.ThreadID, Direction: value.Direction, ActorID: value.ActorID, Body: value.Body, RequestKey: value.RequestKey, RequestHash: value.RequestHash, Status: value.Status, CreatedAt: value.CreatedAt, ContentType: value.ContentType, DeliveryStatus: value.DeliveryStatus, DeliveryErrorReason: optional(value.DeliveryErrorReason), DraftState: value.DraftState, CitedSourceIDs: "[]"}
	if row.DraftState == "" {
		row.DraftState = types.DraftNone
	}
	if value.ThreadSeq > 0 {
		seq := value.ThreadSeq
		row.ThreadSeq = &seq
	}
	if len(value.CitedSourceIDs) > 0 {
		if data, err := json.Marshal(value.CitedSourceIDs); err == nil {
			row.CitedSourceIDs = string(data)
		}
	}
	if row.ContentType == "" {
		row.ContentType = types.ContentText
	}
	if row.DeliveryStatus == "" {
		row.DeliveryStatus = types.DeliveryReceived
	}
	if len(value.MediaKinds) > 0 {
		data, _ := json.Marshal(placeholderMeta{MediaKinds: value.MediaKinds})
		meta := string(data)
		row.PlaceholderMeta = &meta
	}
	return row
}

// Attachments maps a message's attachment rows (ordered by position) to attachments without resolved media.
func Attachments(rows []messagingmodel.Attachment) []types.MessageAttachment {
	result := make([]types.MessageAttachment, len(rows))
	for i, row := range rows {
		result[i] = types.MessageAttachment{MediaID: row.MediaID, Kind: row.Kind}
	}
	return result
}

// AttachmentRows maps a message's attachments to rows; the position is the attachment's index.
func AttachmentRows(value types.MessagingMessage) []messagingmodel.Attachment {
	rows := make([]messagingmodel.Attachment, len(value.Attachments))
	for i, attachment := range value.Attachments {
		rows[i] = messagingmodel.Attachment{TenantID: value.TenantID, MessageID: value.ID, Position: int16(i), MediaID: attachment.MediaID, Kind: attachment.Kind, CreatedAt: value.CreatedAt}
	}
	return rows
}

func Upload(row messagingmodel.Upload) types.MessagingUpload {
	return types.MessagingUpload{TenantID: row.TenantID, MediaID: row.MediaID, TurnID: row.TurnID, ActorID: row.ActorID, Kind: row.Kind, CreatedAt: row.CreatedAt}
}
func UploadRow(value types.MessagingUpload) messagingmodel.Upload {
	return messagingmodel.Upload{TenantID: value.TenantID, MediaID: value.MediaID, TurnID: value.TurnID, ActorID: value.ActorID, Kind: value.Kind, CreatedAt: value.CreatedAt}
}

// ConversationView maps a read model row back to the thread and its latest session (nil when the thread never had
// one).
func ConversationView(row messagingmodel.ConversationView) (types.MessagingThread, *types.MessagingTurn) {
	thread := types.MessagingThread{ID: row.ThreadID, TenantID: row.TenantID, ExternalKey: row.ExternalKey, DisplayName: row.DisplayName, CreatedAt: row.ThreadCreatedAt, UpdatedAt: row.ThreadUpdatedAt, ConnectionID: text(row.ConnectionID), RecipientID: text(row.RecipientID), AvatarMediaID: text(row.AvatarMediaID),
		LastSeq: row.LastSeq, AgentID: row.AgentID, State: row.State, Version: row.ThreadVersion, WaitingSince: row.WaitingSince, WaitingReason: text(row.WaitingReason)}
	if row.TurnID == nil {
		return thread, nil
	}
	turn := types.MessagingTurn{ID: *row.TurnID, TenantID: row.TenantID, ThreadID: row.ThreadID, Lifecycle: text(row.Lifecycle), HandlerKind: text(row.HandlerKind), HandlerMemberID: text(row.HandlerMemberID),
		ReviewPending: row.ReviewPending, ClosedAt: row.ClosedAt, CloseCause: text(row.CloseCause), Outcome: text(row.Outcome), HandoffReason: text(row.HandoffReason),
		LastSeq: row.TurnLastSeq}
	if row.OpenedAt != nil {
		turn.OpenedAt = *row.OpenedAt
	}
	if row.FirstSeq != nil {
		turn.FirstSeq = *row.FirstSeq
	}
	if row.ContextRevision != nil {
		turn.ContextRevision = *row.ContextRevision
	}
	if row.TurnVersion != nil {
		turn.Version = *row.TurnVersion
	}
	if row.LastActivityAt != nil {
		turn.LastActivityAt = *row.LastActivityAt
	}
	return thread, &turn
}

// Session joins a turn with its first message and linked orders; the message count comes from the turn's range, read
// up to threadLastSeq while the turn is open (types.MessagingTurn.MessageCount).
func Session(turn messagingmodel.Turn, threadLastSeq int64, stats messagingmodel.SessionStats, orders []messagingmodel.SessionOrder) types.MessagingSession {
	value := Turn(turn)
	session := types.MessagingSession{Turn: value, MessageCount: value.MessageCount(threadLastSeq), FirstMessageID: stats.FirstMessageID, Orders: []types.SessionOrder{}}
	for _, order := range orders {
		session.Orders = append(session.Orders, types.SessionOrder{ID: order.ID, OrderNumber: order.OrderNumber, Status: order.Status})
	}
	return session
}

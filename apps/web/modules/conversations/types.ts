import type { InboxFilter } from "./services/messaging";
import type { ChatMessage, ConsultDraft, ConsultProduct } from "./services/consultant";

/** Reasons staff can give when handing a conversation to the waiting queue. */
export const handoffReasons = [
  "customer_requested_staff",
  "insufficient_information",
  "ai_error",
  "business_review",
  "staff_handoff",
] as const;
export type HandoffReason = (typeof handoffReasons)[number];

/** Every needs-human reason with a localized label: staff reasons plus bot_off (a customer wrote while the bot was off). */
export const needsHumanReasons = [...handoffReasons, "bot_off"] as const;

/** Session outcomes (proposed set; owner decision pending). */
export const sessionOutcomes = ["order_placed", "consulted", "price_inquiry", "complaint", "no_response", "other"] as const;
export type SessionOutcome = (typeof sessionOutcomes)[number];
/** Longest session note the API accepts. */
export const maxSessionNote = 1000;

/** Delivery failure codes that have a localized explanation. */
export const deliveryReasons = [
  "window_24h",
  "auth_expired",
  "rate_limit",
  "invalid_recipient",
  "bot_blocked",
  "chat_not_found",
  "media_unavailable",
  "media_rejected",
  "transport",
  "expired",
  "connection_inactive",
  "connection_paused",
  "connection_disconnected",
  "cancelled",
] as const;
export type DeliveryReason = (typeof deliveryReasons)[number];

/**
 * Failures a staff member may resend unchanged: temporary channel or connection problems. The others need a
 * different action first (the 24-hour window, reconnecting the channel, other files), so resending would fail again.
 */
export const resendableReasons: readonly DeliveryReason[] = ["rate_limit", "transport", "expired", "connection_inactive"];

/** Attachment kinds that have a localized name. */
export const mediaKinds = ["image", "video", "audio", "file", "sticker"] as const;
export type MediaKind = (typeof mediaKinds)[number];

/** Inbox list filters shown on the desk. */
export type DeskFilter = Extract<InboxFilter, "bot" | "review" | "handoff" | "waiting" | "mine" | "all">;

export type ThreadCommand = "claim" | "assign" | "handoff" | "return-to-bot" | "resolve";

/** One message in the consultant chat, with the structured parts streamed alongside it. */
export type ConsultTurn = ChatMessage & {
  products?: ConsultProduct[];
  draft?: ConsultDraft;
  replies?: string[];
  needsHuman?: boolean;
};

import type { InboxFilter } from "./services/messaging";

/** Reasons a member gives when releasing a conversation to the agent's team. */
export const handoffReasons = [
  "customer_requested_staff",
  "insufficient_information",
  "ai_error",
  "business_review",
  "staff_handoff",
] as const;
export type HandoffReason = (typeof handoffReasons)[number];

/**
 * Why a conversation waits for staff (and why a session was handed over), each with a localized label: a new
 * conversation of a team agent, the bot was off, the bot's and the members' handover reasons.
 */
export const waitingReasons = ["new_conversation", "bot_off", ...handoffReasons] as const;
export type WaitingReason = (typeof waitingReasons)[number];

/** How a session closed (design 4.2); expired and closed_manually ended the conversation. */
export const closeCauses = [
  "expired",
  "closed_manually",
  "handed_off",
  "taken_over",
  "reassigned",
  "released",
  "returned_to_bot",
  "rerouted",
] as const;
export type CloseCause = (typeof closeCauses)[number];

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
export type DeskFilter = InboxFilter;


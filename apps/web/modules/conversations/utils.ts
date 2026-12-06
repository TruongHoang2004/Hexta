import type { ChipTone } from "@/components/primitives";
import type { Translate } from "@/lib/i18n/translate";
import type { ChannelConnection, ChannelPlatform } from "@/modules/settings";
import type {
  MessageAttachment,
  MessagingDetail,
  MessagingMessage,
  MessagingSession,
  MessagingTurn,
} from "./services/messaging";
import { checkoutKey, type ConsultDraft } from "./services/consultant";
import {
  deliveryReasons,
  mediaKinds,
  needsHumanReasons,
  resendableReasons,
  sessionOutcomes,
  type DeliveryReason,
  type MediaKind,
} from "./types";

export function isOneOf<T extends string>(values: readonly T[], value: string): value is T {
  return (values as readonly string[]).includes(value);
}

export const formatVnd = (value: string | number) =>
  new Intl.NumberFormat("vi-VN", { style: "currency", currency: "VND" }).format(Number(value));

/** Label and tone for a turn's handling state, from the viewer's perspective. */
export function turnState(
  t: Translate,
  turn: MessagingTurn | null | undefined,
  userID: string | undefined,
): { label: string; tone: ChipTone } {
  if (turn?.lifecycle === "closed" || turn?.handling_state === "CLOSED") {
    return { label: t("desk.states.CLOSED"), tone: "neutral" };
  }
  switch (turn?.handling_state) {
    case "BOT_ACTIVE":
      return { label: t("desk.states.BOT_ACTIVE"), tone: "neutral" };
    case "WAITING_STAFF":
      return { label: t("desk.states.WAITING_STAFF"), tone: "warning" };
    case "STAFF_ACTIVE":
      return turn.assignee_id && turn.assignee_id === userID
        ? { label: t("desk.states.STAFF_ACTIVE_ME"), tone: "solid" }
        : { label: t("desk.states.STAFF_ACTIVE"), tone: "neutral" };
    default:
      return { label: t("desk.states.UNKNOWN"), tone: "warning" };
  }
}

/** Localized needs-human reason; a flag raised without a handoff reason reads as a new customer message. */
export function needsHumanReason(t: Translate, turn: MessagingTurn): string {
  const code = turn.needs_human_reason ?? "";
  return isOneOf(needsHumanReasons, code) ? t(`desk.reasons.${code}`) : t("desk.needsHumanPanel.defaultReason");
}

/** Real channel of a conversation, or null for simulated ones. */
export function threadPlatform(detail: MessagingDetail | null): ChannelPlatform | null {
  const source = detail?.conversation.source;
  return source === "facebook" || source === "telegram" || source === "testplatform" ? source : null;
}

export interface ThreadAccess {
  assigned: boolean;
  canReply: boolean;
  canClaim: boolean;
  canHandoff: boolean;
  canReturn: boolean;
  /** Only the assigned sale can resolve needs-human; the API enforces it. */
  canResolve: boolean;
  /** Why the composer is disabled, or "" when the viewer can reply. */
  readOnlyReason: string;
}

/**
 * What the viewer may do in a thread. UI gating only: the API authorizes every command and send.
 * `connections` is null while unknown, which never locks the composer.
 */
export function threadAccess(args: {
  t: Translate;
  detail: MessagingDetail | null;
  connections: ChannelConnection[] | null;
  userID: string | undefined;
  owner: boolean;
  channelName: string;
  assigneeName: string;
  /** The tenant's reply mode is off: the API refuses a return to the bot, so the action is hidden. */
  botOff?: boolean;
}): ThreadAccess {
  const { t, detail, connections, userID, owner, channelName, assigneeName, botOff = false } = args;
  const turn = detail?.conversation.turn;
  const platform = threadPlatform(detail);
  const assigned = !!userID && turn?.assignee_id === userID;
  // A known connection that is not active (paused, auth_expired, or disconnected and so absent) locks the composer.
  const connectionID = detail?.conversation.thread.connection_id;
  const connection = connections?.find((c) => c.id === connectionID);
  const locked = !!platform && !!connectionID && connections !== null && connection?.status !== "active";
  const lockReason = !connection
    ? t("desk.readOnly.disconnected", { channel: channelName })
    : connection.status === "paused"
      ? t("desk.readOnly.paused", { channel: channelName })
      : platform === "telegram"
        ? t("desk.readOnly.expiredTelegram")
        : platform === "testplatform"
          ? t("desk.readOnly.expiredTestPlatform")
          : t("desk.readOnly.expiredFacebook");
  const open = turn?.lifecycle === "open";
  const canReply = !locked && open && assigned && turn?.control === "sales";
  const readOnlyReason = locked
    ? lockReason
    : canReply || !turn
      ? ""
      : !open
        ? t("desk.readOnly.closed")
        : turn.assignee_id && !assigned
          ? t("desk.readOnly.otherStaff", { name: assigneeName })
          : turn.handling_state === "BOT_ACTIVE"
            ? t("desk.readOnly.bot")
            : t("desk.readOnly.waiting");
  return {
    assigned,
    canReply,
    readOnlyReason,
    canClaim: open && (!turn.assignee_id || assigned),
    canHandoff: open && turn.handling_state !== "WAITING_STAFF" && (assigned || owner || turn.handling_state === "BOT_ACTIVE"),
    canReturn: open && !botOff && (assigned || owner) && turn.control === "sales",
    canResolve: open && assigned && turn.handling_state === "STAFF_ACTIVE" && turn.needs_human,
  };
}

export interface ProposalAccess {
  /** The viewer may send the proposal (UI gating only; the API authorizes the send). */
  canSend: boolean;
  /** Sending from bot handling claims the conversation for the viewer. */
  claimsOnSend: boolean;
  canDiscard: boolean;
  canRegenerate: boolean;
}

/** What the viewer may do with a bot proposal, mirroring the API rules. A new proposal is refused while the bot is off. */
export function proposalAccess(
  turn: MessagingTurn | null | undefined,
  userID: string | undefined,
  owner: boolean,
  botOff = false,
): ProposalAccess {
  const open = turn?.lifecycle === "open";
  const assigned = !!userID && turn?.assignee_id === userID;
  const bot = open && turn?.handling_state === "BOT_ACTIVE";
  const staffMine = open && turn?.handling_state === "STAFF_ACTIVE" && assigned;
  return {
    canSend: bot || staffMine,
    claimsOnSend: bot,
    canDiscard: open && (owner || assigned || !turn?.assignee_id),
    canRegenerate: !botOff && (bot || staffMine),
  };
}

/** Hands a draft to the checkout page. Throws when session storage is unavailable. */
export function saveCheckoutDraft(tenantID: string, draft: ConsultDraft) {
  sessionStorage.setItem(checkoutKey(tenantID), JSON.stringify(draft));
}

/** A single-item draft for buying one variant directly. */
export function singleItemDraft(item: {
  product_id: string;
  variant_id: string;
  product_name: string;
  price: string;
}): ConsultDraft {
  return {
    draft_id: crypto.randomUUID(),
    total_amount: item.price,
    items: [
      {
        product_id: item.product_id,
        variant_id: item.variant_id,
        product_name: item.product_name,
        quantity: 1,
        unit_price: item.price,
      },
    ],
  };
}

/** What the viewer may do with a session. UI gating only: the API authorizes close and outcome edits. */
export function sessionAccess(turn: MessagingTurn, userID: string | undefined, owner: boolean) {
  const open = turn.lifecycle === "open";
  const assignedStaff = !!userID && turn.assignee_id === userID && turn.handling_state === "STAFF_ACTIVE";
  return {
    canClose: open && (owner || assignedStaff),
    canEditOutcome: !open && (owner || (!!userID && turn.last_handler_id === userID)),
  };
}

/** "start – end" of a session (end is "now" while it is open). */
export function sessionRange(t: Translate, session: Pick<MessagingSession, "opened_at" | "turn">, locale?: string): string {
  const format = (value: string) => new Date(value).toLocaleString(locale);
  const start = session.opened_at ? format(session.opened_at) : "";
  return session.turn.closed_at
    ? t("desk.sessions.range", { start, end: format(session.turn.closed_at) })
    : t("desk.sessions.ongoing", { start });
}

/**
 * Whether the viewer may resend a failed reply: their own channel reply in the current session, failed for a
 * temporary reason (or no stated reason), while they can reply. Its files are their uploads on this session, which
 * the API accepts again.
 */
export function canResend(
  message: MessagingMessage,
  turn: MessagingTurn | null | undefined,
  userID: string | undefined,
  canReply: boolean,
): boolean {
  const reason = message.delivery_error_reason;
  return (
    canReply &&
    !!userID &&
    message.direction === "outbound" &&
    message.status === "channel" &&
    message.actor_id === userID &&
    message.delivery_status === "failed" &&
    message.turn_id === turn?.id &&
    (!reason || (isOneOf<DeliveryReason>(deliveryReasons, reason) && resendableReasons.includes(reason)))
  );
}

/**
 * Failed replies that were already sent again: a later reply from the same person in the same session carries the
 * same text and files and did not fail. Read from the history, so it holds after a reload. `messages` may be in
 * either order; timestamps decide which came later.
 */
export function resentReplies(messages: MessagingMessage[]): Set<string> {
  const signature = (message: MessagingMessage) =>
    `${message.turn_id}|${message.actor_id}|${message.body.trim()}|${attachmentsOf(message)
      .map((attachment) => attachment.media_id)
      .join(",")}`;
  const latestOK = new Map<string, number>();
  for (const message of messages) {
    if (message.direction !== "outbound" || message.delivery_status === "failed") continue;
    const at = Date.parse(message.created_at);
    const key = signature(message);
    if (at > (latestOK.get(key) ?? -Infinity)) latestOK.set(key, at);
  }
  const resent = new Set<string>();
  for (const message of messages) {
    if (message.delivery_status !== "failed") continue;
    const later = latestOK.get(signature(message));
    if (later !== undefined && later > Date.parse(message.created_at)) resent.add(message.id);
  }
  return resent;
}

/** Local calendar day of a timestamp, for grouping messages under a date divider. */
export const dayKey = (value: string): string => new Date(value).toDateString();

/** "Today", "Yesterday" or the localized date of a message's day. */
export function dayLabel(t: Translate, value: string, locale?: string, now: Date = new Date()): string {
  const day = new Date(value);
  const yesterday = new Date(now);
  yesterday.setDate(now.getDate() - 1);
  if (day.toDateString() === now.toDateString()) return t("desk.today");
  if (day.toDateString() === yesterday.toDateString()) return t("desk.yesterday");
  return day.toLocaleDateString(locale, {
    day: "numeric",
    month: "numeric",
    year: day.getFullYear() === now.getFullYear() ? undefined : "numeric",
  });
}

/** Localized outcome of a session, or the "no outcome" text. */
export function sessionOutcome(t: Translate, turn: MessagingTurn): string {
  const code = turn.outcome ?? "";
  return isOneOf(sessionOutcomes, code) ? t(`desk.sessions.outcomes.${code}`) : t("desk.sessions.noOutcome");
}

/** Localized close cause of a closed session. */
export function sessionCause(t: Translate, turn: MessagingTurn): string {
  return turn.close_cause === "closed_manually" ? t("desk.sessions.cause.closed_manually") : t("desk.sessions.cause.expired");
}

/** First character of a name (whole code point, so emoji and accented names stay intact) for an avatar. */
export const initialOf = (name: string) => (Array.from(name.trim())[0] ?? "?").toUpperCase();

/** Attachments of a message; older API builds omit the field. */
export const attachmentsOf = (message: MessagingMessage): MessageAttachment[] => message.attachments ?? [];

/** The worker has not finished this attachment yet, so a later read may return it ready. */
export const isMediaPending = (attachment: MessageAttachment) =>
  attachment.status === "pending" || attachment.status === "processing";

/** Media ids still processing in a conversation, sorted and joined: a newly arrived one changes the key. */
export function pendingMediaKey(detail: MessagingDetail | null): string {
  const ids = (detail?.messages ?? []).flatMap((message) =>
    attachmentsOf(message)
      .filter(isMediaPending)
      .map((attachment) => attachment.media_id),
  );
  return ids.sort().join(",");
}

/** Distinct URL expiry times (ms) of ready attachments, ascending and joined. */
export function mediaExpiryKey(detail: MessagingDetail | null): string {
  const times = new Set<number>();
  for (const message of detail?.messages ?? []) {
    for (const attachment of attachmentsOf(message)) {
      if (attachment.status !== "ready" || !attachment.urls_expire_at) continue;
      const at = Date.parse(attachment.urls_expire_at);
      if (Number.isFinite(at)) times.add(at);
    }
  }
  return [...times].sort((a, b) => a - b).join(",");
}

/** Kinds the customer sent that have no stored attachment (e.g. stickers, voice): each stored attachment covers one. */
export function unstoredMediaKinds(message: MessagingMessage): string[] {
  const remaining = [...(message.placeholder_meta?.media_kinds ?? [])];
  const attachments = attachmentsOf(message);
  if (attachments.length >= remaining.length) return [];
  for (const attachment of attachments) {
    const index = remaining.indexOf(attachment.kind);
    remaining.splice(index >= 0 ? index : remaining.length - 1, 1);
  }
  return remaining;
}

/** Human-readable size such as "1,5 MB", in the viewer's locale. */
export function formatBytes(bytes: number, locale?: string): string {
  const units = ["byte", "kilobyte", "megabyte", "gigabyte"] as const;
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return new Intl.NumberFormat(locale, {
    style: "unit",
    unit: units[unit],
    unitDisplay: "short",
    maximumFractionDigits: unit === 0 ? 0 : 1,
  }).format(value);
}

/** Localized name of one attachment kind ("hình ảnh"), or the generic attachment name for unknown kinds. */
export function mediaKindName(t: Translate, kind: string): string {
  return isOneOf<MediaKind>(mediaKinds, kind) ? t(`desk.media.${kind}`) : t("desk.media.attachment");
}

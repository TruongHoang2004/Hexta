import type { ChipTone } from "@/components/primitives";
import type { Translate } from "@/lib/i18n/translate";
import type { ChannelConnection, ChannelPlatform } from "@/modules/settings";
import type { DeskAccess } from "./services/desk-actions";
import type { SessionRange } from "./services/history";
import type {
  Conversation,
  MessageAttachment,
  MessagingDetail,
  MessagingMessage,
  MessagingSession,
  MessagingTurn,
} from "./services/messaging";
import {
  closeCauses,
  deliveryReasons,
  mediaKinds,
  resendableReasons,
  sessionOutcomes,
  waitingReasons,
  type DeliveryReason,
  type MediaKind,
} from "./types";

export function isOneOf<T extends string>(values: readonly T[], value: string): value is T {
  return (values as readonly string[]).includes(value);
}

export const formatVnd = (value: string | number) =>
  new Intl.NumberFormat("vi-VN", { style: "currency", currency: "VND" }).format(Number(value));

/** Label and tone of a conversation's state, from the viewer's perspective; `handler` names another handling member. */
export function stateChip(
  t: Translate,
  conversation: Pick<Conversation, "thread" | "turn"> | null | undefined,
  userID: string | undefined,
  handler = "",
): { label: string; tone: ChipTone } {
  switch (conversation?.thread.state) {
    case "bot":
      return { label: t("desk.states.bot"), tone: "neutral" };
    case "waiting":
      return { label: t("desk.states.waiting"), tone: "warning" };
    case "member":
      return conversation.turn?.handler_member_id && conversation.turn.handler_member_id === userID
        ? { label: t("desk.states.memberMe"), tone: "solid" }
        : { label: handler ? t("desk.states.memberNamed", { name: handler }) : t("desk.states.member"), tone: "neutral" };
    default:
      return { label: t("desk.states.idle"), tone: "neutral" };
  }
}

/** Localized reason a conversation waits for staff or a session was handed over; "" when there is none. */
export function waitingReason(t: Translate, code: string | undefined): string {
  return code && isOneOf(waitingReasons, code) ? t(`desk.reasons.${code}`) : "";
}

/** Who handled a session: the agent's bot (by the agent's name) or a member. */
export function handlerName(
  t: Translate,
  turn: Pick<MessagingTurn, "handler_kind" | "handler_member_id">,
  agentName: string,
  memberName: (id: string | null | undefined) => string,
): string {
  return turn.handler_kind === "bot" ? agentName || t("desk.sessions.bot") : memberName(turn.handler_member_id);
}

/** When the conversation last changed: its latest session's activity or the conversation's own update. */
export function lastActivity(conversation: Conversation): string {
  const turn = conversation.turn?.last_activity_at;
  return turn && Date.parse(turn) > Date.parse(conversation.thread.updated_at) ? turn : conversation.thread.updated_at;
}

/** Real channel of a conversation, or null for simulated ones. */
export function threadPlatform(detail: MessagingDetail | null): ChannelPlatform | null {
  const source = detail?.conversation.source;
  return source === "facebook" || source === "telegram" || source === "testplatform" ? source : null;
}

export interface ReplyLock {
  /** The viewer may send now: they handle the open session and its channel is usable. */
  canReply: boolean;
  /** Why the composer is locked, or "" when the viewer can reply. */
  readOnlyReason: string;
}

/**
 * Whether the composer is open for the viewer, and why not. UI gating only: the API authorizes every send. Only the
 * member who handles the open session sends; `connections` is null while unknown, which never locks the composer.
 */
export function replyLock(args: {
  t: Translate;
  detail: MessagingDetail | null;
  access: DeskAccess;
  connections: ChannelConnection[] | null;
  channelName: string;
  /** The member handling the conversation, for "{name} is handling it". */
  handlerName: string;
  teamName: string;
}): ReplyLock {
  const { t, detail, access, connections, channelName, handlerName, teamName } = args;
  const platform = threadPlatform(detail);
  // A known connection that is not active (paused, auth_expired, or disconnected and so absent) locks the composer.
  const connectionID = detail?.conversation.thread.connection_id;
  const connection = connections?.find((c) => c.id === connectionID);
  const locked = !!platform && !!connectionID && connections !== null && connection?.status !== "active";
  if (locked) {
    const reason = !connection
      ? t("desk.readOnly.disconnected", { channel: channelName })
      : connection.status === "paused"
        ? t("desk.readOnly.paused", { channel: channelName })
        : platform === "telegram"
          ? t("desk.readOnly.expiredTelegram")
          : platform === "testplatform"
            ? t("desk.readOnly.expiredTestPlatform")
            : t("desk.readOnly.expiredFacebook");
    return { canReply: false, readOnlyReason: reason };
  }
  if (access.canReply || !detail) return { canReply: access.canReply, readOnlyReason: "" };
  switch (detail.conversation.thread.state) {
    case "bot":
      return { canReply: false, readOnlyReason: t("desk.readOnly.bot") };
    case "waiting":
      return {
        canReply: false,
        readOnlyReason: teamName ? t("desk.readOnly.waitingTeam", { team: teamName }) : t("desk.readOnly.waiting"),
      };
    case "member":
      return { canReply: false, readOnlyReason: t("desk.readOnly.otherStaff", { name: handlerName }) };
    default:
      return { canReply: false, readOnlyReason: t("desk.readOnly.idle") };
  }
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
 * Whether the viewer may resend a failed reply: their own channel reply in the open session they handle, failed for a
 * temporary reason (or no stated reason), while they can reply. Its files are their uploads on this session, which
 * the API accepts again.
 */
export function canResend(
  message: MessagingMessage,
  session: SessionRange | undefined,
  userID: string | undefined,
  canReply: boolean,
): boolean {
  const reason = message.delivery_error_reason;
  return (
    canReply &&
    !!userID &&
    !!session &&
    message.direction === "outbound" &&
    message.status === "channel" &&
    message.actor_id === userID &&
    message.delivery_status === "failed" &&
    message.thread_seq >= session.first_seq &&
    (!reason || (isOneOf<DeliveryReason>(deliveryReasons, reason) && resendableReasons.includes(reason)))
  );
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

/**
 * Localized outcome of a closed session: the recorded one, the "no outcome" text for a session that ended the
 * conversation, or "" for a handover without an outcome.
 */
export function sessionOutcome(t: Translate, turn: MessagingTurn): string {
  const code = turn.outcome ?? "";
  if (isOneOf(sessionOutcomes, code)) return t(`desk.sessions.outcomes.${code}`);
  return turn.close_cause === "expired" || turn.close_cause === "closed_manually" ? t("desk.sessions.noOutcome") : "";
}

/** Localized close cause of a closed session, with the handover reason when there is one. */
export function sessionCause(t: Translate, turn: MessagingTurn): string {
  const cause = turn.close_cause && isOneOf(closeCauses, turn.close_cause) ? t(`desk.sessions.cause.${turn.close_cause}`) : "";
  const reason = waitingReason(t, turn.handoff_reason);
  return reason ? `${cause || t("desk.sessions.closed")} · ${reason}` : cause || t("desk.sessions.closed");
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

/**
 * The conversation's latest session as a session list entry, from the session inside the conversation: its message
 * count comes from its range (an open session's range ends at the conversation's last message number). Orders and the
 * first message are only known from the session list.
 */
export function latestSession(turn: MessagingTurn, threadLastSeq: number): MessagingSession {
  const end = turn.last_seq ?? threadLastSeq;
  return {
    turn,
    opened_at: turn.opened_at,
    first_seq: turn.first_seq,
    last_seq: turn.last_seq,
    message_count: Math.max(0, end - turn.first_seq + 1),
    first_message_id: "",
    orders: [],
  };
}

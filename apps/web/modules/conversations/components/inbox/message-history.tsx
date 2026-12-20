"use client";

import { useEffect, useEffectEvent, useMemo, useRef, useState } from "react";
import { secondaryClass } from "@/components/primitives";
import { useLocale, useT } from "@/lib/i18n/provider";
import type { ChannelPlatform } from "@/modules/settings";
import type { SessionFocus } from "../../hooks/use-session-jump";
import { historyEntries } from "../../services/history";
import type { MessagingDetail, MessagingMessage, MessagingSession } from "../../services/messaging";
import { dayKey, dayLabel, sessionCause, sessionOutcome, sessionRange, waitingReason } from "../../utils";
import { DayDivider } from "./day-divider";
import { MessageBubble } from "./message-bubble";
import { TurnDivider } from "./turn-divider";

const NEAR_BOTTOM_PX = 80;

/** DOM id of the divider that starts a session in the history. */
const sessionAnchorID = (turnID: string) => `session-start-${turnID}`;

/**
 * Messages oldest first by conversation number, with a button to page in older ones. A divider starts each session
 * with its handler (the agent's bot or a member), time range and, once closed, how it ended; a "waiting for staff"
 * divider starts each stretch of messages that arrived while no session was open; the latest session's close and the
 * present wait end the history. A newly arrived message scrolls into view when the reader is already at the bottom;
 * otherwise a "new messages" button keeps their place. `focus` scrolls to a session's divider once it is loaded, then
 * `onFocused` clears it so later loads (polls, older pages) do not scroll back.
 */
export function MessageHistory({
  detail,
  sessions,
  handler,
  teamName,
  platform,
  busy,
  focus,
  onFocused,
  onLoadOlder,
  onMediaError,
  resend,
}: {
  detail: MessagingDetail;
  /** Loaded sessions; `complete` once every page is loaded (dividers are only placed where the data says so). */
  sessions: { items: MessagingSession[]; complete: boolean };
  /** Who handled a session: the bot agent's name or the member's. */
  handler: (session: MessagingSession) => string;
  /** The team a waiting conversation waits for; "" while unknown. */
  teamName: string;
  platform: ChannelPlatform | null;
  busy: boolean;
  /** Session to scroll to; `key` changes on every jump request. */
  focus: SessionFocus | null;
  /** Called once the history has scrolled to `focus`. */
  onFocused: () => void;
  onLoadOlder: () => void;
  /** An image or video failed to load; the thread re-reads to get fresh media URLs. */
  onMediaError: (mediaID: string) => void;
  /** Which failed replies may be sent again, and how. */
  resend: {
    allowed: (message: MessagingMessage) => boolean;
    busyID: string;
    disabled: boolean;
    onResend: (message: MessagingMessage) => void;
  };
}) {
  const t = useT();
  const locale = useLocale();
  const list = useRef<HTMLOListElement>(null);
  const { thread } = detail.conversation;
  const entries = useMemo(
    () =>
      historyEntries({
        messages: detail.messages,
        sessions: sessions.items,
        complete: sessions.complete,
        allMessages: !detail.next_cursor,
        waiting: thread.state === "waiting",
        dayKey,
      }),
    [detail.messages, detail.next_cursor, sessions.items, sessions.complete, thread.state],
  );

  const atBottom = useRef(true);
  const [unseen, setUnseen] = useState(false);
  // Messages are newest first, so the first id changes exactly when something newer arrives.
  const newestID = detail.messages[0]?.id;
  const seenNewest = useRef<string | undefined>(undefined);
  useEffect(() => {
    const element = list.current;
    const first = seenNewest.current === undefined;
    seenNewest.current = newestID;
    if (!element) return;
    if (first || atBottom.current) {
      element.scrollTop = element.scrollHeight;
      return;
    }
    setUnseen(true);
  }, [newestID]);
  function onScroll() {
    const element = list.current;
    if (!element) return;
    atBottom.current = element.scrollHeight - element.scrollTop - element.clientHeight < NEAR_BOTTOM_PX;
    if (atBottom.current) setUnseen(false);
  }

  // Declared after the bottom-scroll effect so a session jump wins over it on the same render.
  const focused = useEffectEvent(() => onFocused());
  useEffect(() => {
    if (!focus) return;
    const anchor = list.current?.querySelector<HTMLElement>(`#${CSS.escape(sessionAnchorID(focus.turnID))}`);
    if (anchor) {
      anchor.scrollIntoView({ block: "start", behavior: "smooth" });
      anchor.focus({ preventScroll: true });
      focused();
    }
  }, [focus, entries]);

  function startLabel(session: MessagingSession) {
    const head = t("desk.sessions.dividerOpened", { handler: handler(session), range: sessionRange(t, session, locale) });
    if (session.turn.lifecycle === "open") return head;
    return [head, sessionCause(t, session.turn), sessionOutcome(t, session.turn)].filter(Boolean).join(" · ");
  }
  function closedLabel(session: MessagingSession) {
    const parts = [sessionCause(t, session.turn), sessionOutcome(t, session.turn)].filter(Boolean).join(" · ");
    return thread.state === "idle"
      ? t("desk.sessions.dividerClosedIdle", { details: parts })
      : t("desk.sessions.dividerClosed", { details: parts });
  }
  function waitingLabel(current: boolean) {
    if (!current) return t("desk.sessions.dividerWaiting");
    const since = thread.waiting_since ? new Date(thread.waiting_since).toLocaleString(locale) : "";
    const head = since
      ? teamName
        ? t("desk.sessions.dividerWaitingTeamSince", { team: teamName, since })
        : t("desk.sessions.dividerWaitingSince", { since })
      : t("desk.sessions.dividerWaiting");
    const reason = waitingReason(t, thread.waiting_reason);
    return reason ? `${head} · ${reason}` : head;
  }

  return (
    <>
      {detail.next_cursor && (
        <button type="button" className={`${secondaryClass} self-center`} disabled={busy} onClick={onLoadOlder}>
          {t("desk.loadOlder")}
        </button>
      )}
      <ol
        ref={list}
        onScroll={onScroll}
        className="min-h-0 flex-1 space-y-2 overflow-y-auto px-1"
        aria-label={t("desk.history")}
        aria-live="polite"
        aria-relevant="additions"
      >
        {entries.map((entry) => {
          switch (entry.kind) {
            case "day":
              return <DayDivider key={entry.key} label={dayLabel(t, entry.at, locale)} />;
            case "session":
              return (
                <TurnDivider key={entry.key} id={sessionAnchorID(entry.session.turn.id)}>
                  {startLabel(entry.session)}
                </TurnDivider>
              );
            case "closed":
              return <TurnDivider key={entry.key}>{closedLabel(entry.session)}</TurnDivider>;
            case "waiting":
              return (
                <TurnDivider key={entry.key} tone={entry.current ? "warning" : "muted"}>
                  {waitingLabel(entry.current)}
                </TurnDivider>
              );
            default: {
              const { message } = entry;
              return (
                <MessageBubble
                  key={entry.key}
                  message={message}
                  platform={platform}
                  onMediaError={onMediaError}
                  resend={
                    resend.allowed(message)
                      ? {
                          busy: resend.busyID === message.id,
                          disabled: resend.disabled || (!!resend.busyID && resend.busyID !== message.id),
                          onResend: () => resend.onResend(message),
                        }
                      : undefined
                  }
                />
              );
            }
          }
        })}
      </ol>
      {unseen && (
        <button
          type="button"
          className={`${secondaryClass} self-center`}
          onClick={() => {
            const element = list.current;
            if (element) element.scrollTop = element.scrollHeight;
            setUnseen(false);
          }}
        >
          {t("desk.newMessages")}
        </button>
      )}
    </>
  );
}

"use client";

import { secondaryClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { sessionAccess } from "../../services/desk-actions";
import type { MessagingSession } from "../../services/messaging";
import { SessionListItem } from "./session-list-item";

/**
 * The conversation's sessions ("Phiên"), newest first, each with its handler: the agent's bot or one member. Clicking
 * one jumps the thread to where it starts; the open session is highlighted as the current one. Only the open session can be closed
 * (its member or the owner); a closed one is read-only except for its outcome, which the owner or the member who
 * handled it may record. The dialogs live with the thread.
 */
export function SessionPanel({
  tenantID,
  sessions,
  currentTurnID,
  userID,
  owner,
  disabled,
  handler,
  onJump,
  onClose,
  onEditOutcome,
}: {
  tenantID: string;
  sessions: {
    items: MessagingSession[];
    nextCursor: string;
    loading: boolean;
    busy: boolean;
    error: string;
    loadMore: () => Promise<void>;
  };
  currentTurnID: string;
  userID: string | undefined;
  owner: boolean;
  /** Thread commands are running or a send is uncertain. */
  disabled: boolean;
  /** Who handled a session: the bot agent's name or the member's. */
  handler: (session: MessagingSession) => string;
  onJump: (session: MessagingSession) => void;
  onClose: (session: MessagingSession) => void;
  onEditOutcome: (session: MessagingSession) => void;
}) {
  const t = useT();
  const busy = sessions.busy || disabled;
  return (
    <section aria-labelledby="session-panel-title" className="space-y-2 border-t border-border pt-3">
      <h3 id="session-panel-title" className="font-semibold">
        {t("desk.sessions.title")}
      </h3>
      <p className="text-xs text-muted">{t("desk.sessions.help")}</p>
      {sessions.error && (
        <p role="alert" className="text-sm text-error">
          {sessions.error}
        </p>
      )}
      {sessions.loading ? (
        <p role="status" className="text-sm">
          {t("desk.sessions.loading")}
        </p>
      ) : sessions.items.length === 0 ? (
        <p className="text-sm text-muted">{t("desk.sessions.empty")}</p>
      ) : (
        <ol className="max-h-[420px] space-y-2 overflow-y-auto" aria-label={t("desk.sessions.title")}>
          {sessions.items.map((session) => {
            const access = sessionAccess(session.turn, userID, owner);
            return (
              <SessionListItem
                key={session.turn.id}
                tenantID={tenantID}
                session={session}
                current={session.turn.id === currentTurnID && session.turn.lifecycle === "open"}
                handlerName={handler(session)}
                canClose={access.canClose}
                canEditOutcome={access.canEditOutcome}
                disabled={busy}
                onJump={() => onJump(session)}
                onClose={() => onClose(session)}
                onEditOutcome={() => onEditOutcome(session)}
              />
            );
          })}
        </ol>
      )}
      {sessions.nextCursor && (
        <button type="button" className={`${secondaryClass} w-full`} disabled={busy} onClick={() => void sessions.loadMore()}>
          {t("desk.sessions.loadMore")}
        </button>
      )}
    </section>
  );
}

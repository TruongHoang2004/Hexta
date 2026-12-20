"use client";

import { useT } from "@/lib/i18n/provider";
import type { useThreadPanel } from "../../hooks/use-thread-panel";
import { MessageHistory } from "./message-history";
import { ThreadDraft } from "./thread-draft";

/**
 * The middle of the conversation: errors and the uncertain-send warning, the history by session, and the bot's live
 * draft under it.
 */
export function ThreadBody({ tenantID, panel }: { tenantID: string; panel: ReturnType<typeof useThreadPanel> }) {
  const t = useT();
  const { detail, turn, sender, resender, thread } = panel;
  const proposal = detail?.proposals?.[0] ?? null;
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2 bg-background/60 px-2 py-3 sm:px-4">
      {panel.error && (
        <p role="alert" className="text-sm text-error">
          {panel.error} {t("desk.composer.errorSuffix")}
        </p>
      )}
      {sender.uncertain && (
        <p role="status" className="rounded-lg border border-warning bg-warning/15 p-2 text-sm">
          {t("desk.composer.uncertain")}
        </p>
      )}
      {thread.loading ? (
        <p role="status">{t("desk.loadingMessages")}</p>
      ) : (
        detail && (
          <MessageHistory
            detail={detail}
            sessions={panel.sessions}
            handler={panel.handler}
            teamName={panel.teamName}
            platform={panel.platform}
            busy={panel.busy}
            focus={panel.jump.focus}
            onFocused={panel.jump.clearFocus}
            onLoadOlder={() => void thread.loadOlder()}
            onMediaError={panel.media.onMediaError}
            resend={{
              allowed: panel.canResend,
              busyID: resender.busyID,
              disabled: panel.disabled,
              onResend: (message) => {
                if (turn) void resender.resend(turn, message);
              },
            }}
          />
        )
      )}
      {turn && proposal && (
        <div className="max-h-[45%] shrink-0 overflow-y-auto">
          <ThreadDraft
            key={proposal.id}
            tenantID={tenantID}
            turn={turn}
            proposal={proposal}
            mode={detail ? panel.mode : null}
            viewer={panel.viewer}
            handlerName={turn.handler_kind === "member" ? panel.memberName(turn.handler_member_id) : ""}
            onChanged={panel.changed}
            onPoll={thread.poll}
          />
        </div>
      )}
    </div>
  );
}

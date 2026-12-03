"use client";

import { useMemo, useState } from "react";
import type { TenantMember } from "@hexta/sdk";
import { buttonClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { useMemberName } from "@/lib/members";
import { QuickReplyPicker } from "@/modules/quick-replies";
import { platformLabel, type ChannelConnection } from "@/modules/settings";
import { useAuthStore } from "@/store/useAuthStore";
import type { StreamListener } from "../../hooks/use-conversation-stream";
import type { AgentDirectory } from "../../services/turn-actions";
import { useAttachmentUploads } from "../../hooks/use-attachment-uploads";
import { useReplyMode } from "../../hooks/use-reply-mode";
import { useReplySender } from "../../hooks/use-reply-sender";
import { useSessionJump } from "../../hooks/use-session-jump";
import { useSessions } from "../../hooks/use-sessions";
import { useMediaRefresh } from "../../hooks/use-media-refresh";
import { useMessageResend } from "../../hooks/use-message-resend";
import { useThread } from "../../hooks/use-thread";
import type { HandoffReason, ThreadCommand } from "../../types";
import { canResend, resentReplies, threadAccess, threadPlatform } from "../../utils";
import { AssignControl } from "./assign-control";
import { CustomerPanel } from "./customer-panel";
import { HandoffDialog } from "./handoff-dialog";
import { MessageHistory } from "./message-history";
import { NeedsHumanPanel } from "./needs-human-panel";
import { ReplyComposer } from "./reply-composer";
import { SessionPanel } from "./session-panel";
import { ThreadHeader } from "./thread-header";
import { ThreadProposal } from "./thread-proposal";

/** The selected conversation: header, history, reply box and the customer panel. */
export function ThreadPanel({
  tenantID,
  threadID,
  owner,
  members,
  connections,
  agents,
  subscribe,
  onChanged,
  onBack,
}: {
  tenantID: string;
  threadID: string;
  owner: boolean;
  members: TenantMember[];
  // null while unknown; the API still rejects sends on inactive connections.
  connections: ChannelConnection[] | null;
  /** Agents and default team that commands address; null until loaded. */
  agents: AgentDirectory | null;
  subscribe: (listener: StreamListener) => () => void;
  onChanged: () => void;
  /** Back to the conversation list (small screens show one or the other). */
  onBack: () => void;
}) {
  const t = useT();
  const memberName = useMemberName(members);
  const userID = useAuthStore((state) => state.user?.id);
  const thread = useThread({ tenantID, threadID, userID, agents, subscribe, onChanged });
  const { detail } = thread;
  const platform = threadPlatform(detail);
  const media = useMediaRefresh({ detail, poll: thread.poll });
  const uploads = useAttachmentUploads({
    tenantID,
    turnID: detail?.conversation.turn?.id ?? null,
    platform,
  });
  const sender = useReplySender({
    tenantID,
    realChannel: !!platform,
    onSent: () => {
      uploads.clear();
      thread.reload();
      onChanged();
    },
    onStale: () => {
      thread.reload();
      onChanged();
    },
  });
  const resender = useMessageResend({
    tenantID,
    onSent: () => {
      thread.reload();
      onChanged();
    },
    onStale: () => {
      thread.reload();
      onChanged();
    },
  });
  const resentInHistory = useMemo(() => resentReplies(detail?.messages ?? []), [detail?.messages]);
  const replyMode = useReplyMode(tenantID);
  const botOff = replyMode.settings?.reply_mode === "off";
  const [handoffOpen, setHandoffOpen] = useState(false);
  // Small screens hide the customer panel until the header's info button opens it.
  const [infoOpen, setInfoOpen] = useState(false);
  const turn = detail?.conversation.turn;
  const proposal = detail?.proposals?.[0] ?? null;
  const access = threadAccess({
    t,
    detail,
    connections,
    userID,
    owner,
    channelName: platform ? platformLabel[platform] : "",
    assigneeName: turn?.assignee_id ? memberName(turn.assignee_id) : "",
    botOff,
  });
  const sessions = useSessions({
    tenantID,
    threadID,
    // Re-read the sessions whenever the current turn or the newest message changes.
    refresh: `${turn?.id}:${turn?.version}:${turn?.last_activity_at}:${detail?.messages[0]?.id}`,
    onChanged: () => {
      thread.reload();
      onChanged();
    },
  });
  const sessionMap = useMemo(() => new Map(sessions.items.map((row) => [row.turn.id, row])), [sessions.items]);
  const jump = useSessionJump(thread);
  const busy = thread.busy || sender.busy;
  const commandsDisabled = busy || sender.uncertain;
  const error = thread.error || sender.error || resender.error;

  async function run(action: ThreadCommand, assignee: string | null = null, reason: HandoffReason = "staff_handoff") {
    const done = await thread.command(action, assignee, reason);
    if (done) setHandoffOpen(false);
  }
  const claim = () => void run("claim");

  return (
    <>
      <section
        className="fixed inset-0 z-40 flex h-dvh min-w-0 flex-col overflow-hidden bg-surface lg:static lg:z-auto lg:h-full lg:flex-1 lg:rounded-xl lg:border lg:border-border"
        aria-label={t("desk.detailLabel")}
      >
        <ThreadHeader
          detail={detail}
          access={access}
          disabled={commandsDisabled}
          loading={thread.loading || busy}
          infoOpen={infoOpen}
          onBack={onBack}
          onToggleInfo={() => setInfoOpen((open) => !open)}
          onClaim={claim}
          onHandoff={() => setHandoffOpen(true)}
          onReturnToBot={() => void run("return-to-bot")}
          onRefresh={thread.reload}
        />
        <div className="flex min-h-0 flex-1 flex-col gap-2 bg-background/60 px-2 py-3 sm:px-4">
          {error && (
            <p role="alert" className="text-sm text-error">
              {error} {t("desk.composer.errorSuffix")}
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
                sessions={sessionMap}
                platform={platform}
                busy={busy}
                focus={jump.focus}
                onFocused={jump.clearFocus}
                onLoadOlder={() => void thread.loadOlder()}
                onMediaError={media.onMediaError}
                resend={{
                  allowed: (message) =>
                    !resender.resent.has(message.id) &&
                    !resentInHistory.has(message.id) &&
                    canResend(message, turn, userID, access.canReply),
                  busyID: resender.busyID,
                  disabled: busy || sender.uncertain,
                  onResend: (message) => {
                    if (turn) void resender.resend(turn, message);
                  },
                }}
              />
            )
          )}
          {turn && proposal && (
            <div className="max-h-[45%] shrink-0 overflow-y-auto">
              <ThreadProposal
                key={proposal.id}
                tenantID={tenantID}
                turn={turn}
                proposal={proposal}
                mode={replyMode.settings?.reply_mode ?? null}
                userID={userID}
                owner={owner}
                assigneeName={turn.assignee_id ? memberName(turn.assignee_id) : ""}
                onChanged={() => {
                  thread.reload();
                  onChanged();
                }}
                onPoll={thread.poll}
              />
            </div>
          )}
        </div>
        {detail && (
          <ReplyComposer
            platform={platform}
            body={sender.body}
            onBodyChange={sender.setBody}
            canReply={access.canReply}
            readOnlyReason={access.readOnlyReason}
            tools={
              <QuickReplyPicker
                tenantID={tenantID}
                owner={owner}
                disabled={busy || sender.uncertain}
                onPick={(text) => sender.setBody(sender.body.trim() ? `${sender.body.trimEnd()}\n${text}` : text)}
              />
            }
            lockedAction={
              access.canClaim ? (
                <button type="button" className={buttonClass} disabled={commandsDisabled} onClick={claim}>
                  {access.assigned ? t("desk.actions.takeControl") : t("desk.actions.claim")}
                </button>
              ) : undefined
            }
            busy={busy}
            uncertain={sender.uncertain}
            attachments={platform ? uploads : null}
            onSubmit={() => {
              if (turn && access.canReply && uploads.ready) void sender.send(turn, uploads.mediaIDs);
            }}
          />
        )}
      </section>
      <CustomerPanel tenantID={tenantID} detail={detail} openOnSmall={infoOpen} onClose={() => setInfoOpen(false)}>
        <SessionPanel
          tenantID={tenantID}
          sessions={sessions}
          currentTurnID={turn?.id ?? ""}
          userID={userID}
          owner={owner}
          disabled={commandsDisabled}
          memberName={memberName}
          onJump={jump.jump}
        />
        {turn?.needs_human && turn.lifecycle === "open" && (
          <NeedsHumanPanel
            turn={turn}
            canResolve={access.canResolve}
            disabled={commandsDisabled}
            onResolve={() => void run("resolve")}
          />
        )}
        {owner && turn?.lifecycle === "open" && (
          <AssignControl
            key={`${turn.id}:${turn.version}`}
            members={members}
            currentAssignee={turn.assignee_id ?? ""}
            disabled={commandsDisabled}
            onAssign={(assignee) => void run("assign", assignee)}
          />
        )}
      </CustomerPanel>
      <HandoffDialog
        open={handoffOpen}
        busy={busy}
        onCancel={() => setHandoffOpen(false)}
        onConfirm={(reason) => void run("handoff", null, reason)}
      />
    </>
  );
}

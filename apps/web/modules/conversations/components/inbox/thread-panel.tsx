"use client";

import { useState } from "react";
import type { TenantMember } from "@hexta/sdk";
import { buttonClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { QuickReplyPicker } from "@/modules/quick-replies";
import type { ChannelConnection } from "@/modules/settings";
import type { StreamListener } from "../../hooks/use-conversation-stream";
import { useThreadPanel } from "../../hooks/use-thread-panel";
import type { DeskDirectory } from "../../services/desk-actions";
import { AssignControl } from "./assign-control";
import { CustomerPanel } from "./customer-panel";
import { ReleaseDialog } from "./release-dialog";
import { ReplyComposer } from "./reply-composer";
import { SessionOutcomeDialog } from "./session-outcome-dialog";
import { SessionPanel } from "./session-panel";
import { ThreadBody } from "./thread-body";
import { ThreadHeader } from "./thread-header";

/** The selected conversation: header, history with the bot's draft, reply box, the customer panel and dialogs. */
export function ThreadPanel({
  tenantID,
  threadID,
  owner,
  members,
  connections,
  directory,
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
  /** Agents and teams (team members for take and assign); null until loaded. */
  directory: DeskDirectory | null;
  subscribe: (listener: StreamListener) => () => void;
  onChanged: () => void;
  /** Back to the conversation list (small screens show one or the other). */
  onBack: () => void;
}) {
  const t = useT();
  const panel = useThreadPanel({ tenantID, threadID, owner, members, connections, directory, subscribe, onChanged });
  const { detail, turn, access, commands, sessions, sender, uploads } = panel;
  // Small screens hide the customer panel until the header's info button opens it.
  const [infoOpen, setInfoOpen] = useState(false);
  const take = () => void commands.take();
  const takeLabel = access.canTake ? t("desk.actions.take") : t("desk.actions.takeOver");

  return (
    <>
      <section
        className="fixed inset-0 z-40 flex h-dvh min-w-0 flex-col overflow-hidden bg-surface lg:static lg:z-auto lg:h-full lg:flex-1"
        aria-label={t("desk.detailLabel")}
      >
        <ThreadHeader
          detail={detail}
          access={access}
          handlerName={panel.otherHandler}
          disabled={panel.disabled}
          loading={panel.thread.loading || panel.busy}
          infoOpen={infoOpen}
          onBack={onBack}
          onToggleInfo={() => setInfoOpen((open) => !open)}
          onTake={take}
          onRelease={() => panel.setReleaseOpen(true)}
          onReturnToBot={() => void commands.returnToBot()}
          onClose={() => turn && panel.setSessionDialog({ mode: "close", turn })}
          onRefresh={panel.thread.reload}
        />
        <ThreadBody tenantID={tenantID} panel={panel} />
        {detail && (
          <ReplyComposer
            platform={panel.platform}
            body={sender.body}
            onBodyChange={sender.setBody}
            canReply={panel.lock.canReply}
            readOnlyReason={panel.lock.readOnlyReason}
            tools={
              <QuickReplyPicker
                tenantID={tenantID}
                owner={owner}
                disabled={panel.disabled}
                onPick={(text) => sender.setBody(sender.body.trim() ? `${sender.body.trimEnd()}\n${text}` : text)}
              />
            }
            lockedAction={
              access.canTake || access.canTakeOver ? (
                <button type="button" className={buttonClass} disabled={panel.disabled} onClick={take}>
                  {takeLabel}
                </button>
              ) : undefined
            }
            busy={panel.busy}
            uncertain={sender.uncertain}
            attachments={panel.platform ? uploads : null}
            onSubmit={() => {
              if (turn && panel.lock.canReply && uploads.ready) void sender.send(turn, uploads.mediaIDs);
            }}
          />
        )}
      </section>
      <CustomerPanel tenantID={tenantID} detail={detail} openOnSmall={infoOpen} onClose={() => setInfoOpen(false)}>
        <SessionPanel
          tenantID={tenantID}
          sessions={sessions}
          currentTurnID={turn?.id ?? ""}
          userID={panel.userID}
          owner={owner}
          disabled={panel.disabled}
          handler={panel.handler}
          onJump={panel.jump.jump}
          onClose={(session) => panel.setSessionDialog({ mode: "close", turn: session.turn })}
          onEditOutcome={(session) => panel.setSessionDialog({ mode: "outcome", turn: session.turn })}
        />
        {access.canAssign && (
          <AssignControl
            key={`${detail?.conversation.thread.id}:${detail?.conversation.thread.version}`}
            members={members}
            team={panel.team}
            teamName={panel.teamName}
            currentHandler={turn?.lifecycle === "open" && turn.handler_kind === "member" ? turn.handler_member_id : null}
            disabled={panel.disabled}
            onAssign={(memberID) => void commands.assign(memberID)}
          />
        )}
      </CustomerPanel>
      <ReleaseDialog
        open={panel.releaseOpen}
        busy={panel.busy}
        teamName={panel.teamName}
        onCancel={() => panel.setReleaseOpen(false)}
        onConfirm={(reason) =>
          void commands.release(reason).then((done) => {
            if (done) panel.setReleaseOpen(false);
          })
        }
      />
      {panel.sessionDialog && (
        <SessionOutcomeDialog
          key={`${panel.sessionDialog.mode}:${panel.sessionDialog.turn.id}:${panel.sessionDialog.turn.version}`}
          open
          mode={panel.sessionDialog.mode}
          initial={
            panel.sessionDialog.mode === "outcome"
              ? { outcome: panel.sessionDialog.turn.outcome, note: panel.sessionDialog.turn.note }
              : undefined
          }
          busy={sessions.busy}
          error={sessions.commandError}
          onCancel={() => panel.setSessionDialog(null)}
          onConfirm={(input) => {
            const dialog = panel.sessionDialog;
            if (!dialog) return;
            const action = dialog.mode === "close" ? sessions.close : sessions.updateOutcome;
            void action(dialog.turn, input).then((done) => {
              if (done) panel.setSessionDialog(null);
            });
          }}
        />
      )}
    </>
  );
}

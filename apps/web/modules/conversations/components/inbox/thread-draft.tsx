"use client";

import { useDraftActions } from "../../hooks/use-draft-actions";
import { proposalAccess, type BotMode, type Viewer } from "../../services/desk-actions";
import type { MessagingTurn, ReplyProposal } from "../../services/messaging";
import { DraftCard } from "./draft-card";

/** The live bot draft of the selected conversation, wired to its approve/reject/ask-bot actions. */
export function ThreadDraft({
  tenantID,
  turn,
  proposal,
  mode,
  viewer,
  handlerName,
  onChanged,
  onPoll,
}: {
  tenantID: string;
  turn: MessagingTurn;
  proposal: ReplyProposal;
  mode: BotMode | null;
  viewer: Viewer;
  /** The member handling the session, for "only {name} can send"; "" on the bot's session. */
  handlerName: string;
  onChanged: () => void;
  onPoll: () => void;
}) {
  const actions = useDraftActions({ tenantID, turn, proposal, onChanged, onPoll });
  return (
    <DraftCard
      proposal={proposal}
      mode={mode}
      access={proposalAccess(turn, viewer, mode === "off")}
      handlerName={handlerName}
      busy={actions.busy}
      error={actions.error}
      uncertain={actions.uncertain}
      onSend={(text) => void actions.send(text)}
      onDiscard={() => void actions.discard()}
      onRegenerate={() => void actions.regenerate()}
    />
  );
}

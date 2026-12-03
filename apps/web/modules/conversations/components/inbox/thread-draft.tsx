"use client";

import { useDraftActions } from "../../hooks/use-draft-actions";
import type { MessagingTurn, ReplyProposal } from "../../services/messaging";
import type { ReplyMode } from "../../services/reply-mode";
import { proposalAccess } from "../../utils";
import { DraftCard } from "./draft-card";

/** The live bot draft of the selected conversation, wired to its approve/reject/ask-bot actions. */
export function ThreadDraft({
  tenantID,
  turn,
  proposal,
  mode,
  userID,
  owner,
  assigneeName,
  onChanged,
  onPoll,
}: {
  tenantID: string;
  turn: MessagingTurn;
  proposal: ReplyProposal;
  mode: ReplyMode | null;
  userID: string | undefined;
  owner: boolean;
  assigneeName: string;
  onChanged: () => void;
  onPoll: () => void;
}) {
  const actions = useDraftActions({ tenantID, turn, proposal, onChanged, onPoll });
  return (
    <DraftCard
      proposal={proposal}
      mode={mode}
      access={proposalAccess(turn, userID, owner, mode === "off")}
      assigneeName={assigneeName}
      busy={actions.busy}
      error={actions.error}
      uncertain={actions.uncertain}
      onSend={(text) => void actions.send(text)}
      onDiscard={() => void actions.discard()}
      onRegenerate={() => void actions.regenerate()}
    />
  );
}

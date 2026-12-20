"use client";

import { useEffect, useRef, useState } from "react";
import { SDKApiError } from "@hexta/sdk";
import { toast } from "@hexta/ui";
import { useErrorText } from "@/lib/errors";
import { useT } from "@/lib/i18n/provider";
import { messaging, type MessagingTurn, type ReplyProposal } from "../services/messaging";
import { isTurnVersionConflict } from "../services/desk-actions";

/** How often the Desk re-reads a conversation while the bot is still preparing a draft, and for how long. */
const routingPollMs = 3000;
const routingPollLimit = 20;

/**
 * Approves (as-is or edited), rejects and regenerates (ask-bot) the live bot draft of a session (agent conversation P6),
 * at the turn version the Desk shows. A retry after an uncertain approve reuses the same client_message_id and
 * version, so the API replays instead of sending twice. When the turn changed meanwhile (409 TURN_VERSION_CONFLICT)
 * the conversation is refreshed and a toast says so. While the draft is still routing, the conversation is re-read on
 * a short bounded poll.
 */
export function useDraftActions(args: {
  tenantID: string;
  turn: MessagingTurn;
  proposal: ReplyProposal | null;
  /** Called after a command changed the conversation. */
  onChanged: () => void;
  /** Re-reads only this conversation while the draft is still routing. */
  onPoll: () => void;
}) {
  const { tenantID, turn, proposal, onChanged, onPoll } = args;
  const t = useT();
  const errorText = useErrorText();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [uncertain, setUncertain] = useState(false);
  const pending = useRef<{ proposal: string; client_message_id: string; text?: string; version: number } | null>(null);
  const onPollRef = useRef(onPoll);
  useEffect(() => {
    onPollRef.current = onPoll;
  });

  const routingID = proposal?.status === "routing" ? proposal.id : "";
  useEffect(() => {
    if (!routingID) return;
    let polls = 0;
    const timer = setInterval(() => {
      polls += 1;
      if (polls > routingPollLimit) clearInterval(timer);
      else onPollRef.current();
    }, routingPollMs);
    return () => clearInterval(timer);
  }, [routingID]);

  const draftID = proposal?.draft_message_id;

  /** A turn version conflict refreshes the conversation instead of showing an error. */
  function conflicted(err: unknown) {
    if (!isTurnVersionConflict(err)) return false;
    toast.info(t("desk.turnChanged"));
    onChanged();
    return true;
  }

  async function run(action: () => Promise<unknown>) {
    if (busy) return false;
    setBusy(true);
    setError("");
    try {
      await action();
      onChanged();
      return true;
    } catch (err) {
      if (!conflicted(err)) setError(errorText(err));
      return false;
    } finally {
      setBusy(false);
    }
  }

  async function send(text?: string) {
    if (!proposal || busy) return false;
    const input = text?.trim() && text.trim() !== proposal.text ? text.trim() : undefined;
    if (!pending.current || pending.current.proposal !== proposal.id || pending.current.text !== input) {
      pending.current = { proposal: proposal.id, client_message_id: crypto.randomUUID(), text: input, version: turn.version };
    }
    const request = pending.current;
    setBusy(true);
    setError("");
    try {
      if (!draftID) throw new Error("The bot reply has no draft to approve");
      const body = { client_message_id: request.client_message_id, ...(request.text ? { text: request.text } : {}) };
      await messaging.approveDraft(tenantID, draftID, { ...body, expected_turn_version: request.version });
      pending.current = null;
      setUncertain(false);
      onChanged();
      return true;
    } catch (err) {
      const rejected = err instanceof SDKApiError && err.status >= 400 && err.status < 500;
      if (rejected) pending.current = null;
      setUncertain(!rejected);
      if (conflicted(err)) return false;
      setError(errorText(err));
      if (rejected) onChanged();
      return false;
    } finally {
      setBusy(false);
    }
  }

  return {
    busy,
    error,
    uncertain,
    send,
    discard: () => {
      if (!proposal || !draftID) return Promise.resolve(false);
      return run(() => messaging.rejectDraft(tenantID, draftID, turn));
    },
    regenerate: () => run(() => messaging.askBot(tenantID, turn)),
  };
}

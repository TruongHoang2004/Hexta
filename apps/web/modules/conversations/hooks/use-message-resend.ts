"use client";

import { useRef, useState } from "react";
import { SDKApiError } from "@hexta/sdk";
import { toast } from "@hexta/ui";
import { useErrorText } from "@/lib/errors";
import { conversationActionsEnabled } from "@/lib/features";
import { useT } from "@/lib/i18n/provider";
import { messaging, type MessagingMessage, type MessagingTurn } from "../services/messaging";
import { isTurnVersionConflict } from "../services/turn-actions";
import { attachmentsOf } from "../utils";

/**
 * Resends a failed staff reply as a new channel message with the same text and files. The failed message stays in
 * the history as it was. After an uncertain outcome (network error, 5xx) another attempt reuses the same
 * client_message_id, so the API replays instead of sending twice; a rejection (4xx) forgets it. A reply sent again
 * successfully is listed in `resent` so its action can be hidden. It sends through the agent action at the turn
 * version shown; when the conversation changed meanwhile a toast says so and `onStale` refreshes it.
 */
export function useMessageResend(args: { tenantID: string; onSent: () => void; onStale: () => void }) {
  const { tenantID, onSent, onStale } = args;
  const t = useT();
  const errorText = useErrorText();
  const keys = useRef(new Map<string, string>());
  const [busyID, setBusyID] = useState("");
  const [error, setError] = useState("");
  // Failed replies already sent again from this page; their resend action is hidden so they are not sent twice.
  const [resent, setResent] = useState<ReadonlySet<string>>(new Set());

  async function resend(turn: MessagingTurn, message: MessagingMessage) {
    if (busyID) return;
    const key = keys.current.get(message.id) ?? crypto.randomUUID();
    keys.current.set(message.id, key);
    const text = message.body.trim();
    const files = attachmentsOf(message).map((attachment) => attachment.media_id);
    setBusyID(message.id);
    setError("");
    try {
      const content = { client_message_id: key, ...(text ? { text } : {}), ...(files.length ? { attachments: files } : {}) };
      if (conversationActionsEnabled) {
        await messaging.sendAction(tenantID, turn.id, { ...content, expected_turn_version: turn.version });
      } else {
        await messaging.sendChannel(tenantID, turn.id, {
          ...content,
          expected_version: turn.version,
          context_revision: turn.context_revision,
        });
      }
      keys.current.delete(message.id);
      setResent((previous) => new Set(previous).add(message.id));
      onSent();
    } catch (err) {
      if (err instanceof SDKApiError && err.status >= 400 && err.status < 500) keys.current.delete(message.id);
      if (isTurnVersionConflict(err)) {
        toast.info(t("desk.turnChanged"));
        onStale();
      } else {
        setError(errorText(err));
      }
    } finally {
      setBusyID("");
    }
  }

  return { busyID, error, resend, resent };
}

"use client";

import { useRef, useState } from "react";
import { SDKApiError } from "@hexta/sdk";
import { useErrorText } from "@/lib/errors";
import { messaging, type MessagingMessage, type MessagingTurn } from "../services/messaging";
import { attachmentsOf } from "../utils";

/**
 * Resends a failed staff reply as a new channel message with the same text and files. The failed message stays in
 * the history as it was. After an uncertain outcome (network error, 5xx) another attempt reuses the same
 * client_message_id, so the API replays instead of sending twice; a rejection (4xx) forgets it. A reply sent again
 * successfully is listed in `resent` so its action can be hidden.
 */
export function useMessageResend(args: { tenantID: string; onSent: () => void }) {
  const { tenantID, onSent } = args;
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
      await messaging.sendChannel(tenantID, turn.id, {
        client_message_id: key,
        ...(text ? { text } : {}),
        ...(files.length ? { attachments: files } : {}),
        expected_version: turn.version,
        context_revision: turn.context_revision,
      });
      keys.current.delete(message.id);
      setResent((previous) => new Set(previous).add(message.id));
      onSent();
    } catch (err) {
      if (err instanceof SDKApiError && err.status >= 400 && err.status < 500) keys.current.delete(message.id);
      setError(errorText(err));
    } finally {
      setBusyID("");
    }
  }

  return { busyID, error, resend, resent };
}

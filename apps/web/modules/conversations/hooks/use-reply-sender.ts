"use client";

import { useRef, useState } from "react";
import { SDKApiError } from "@hexta/sdk";
import { toast } from "@hexta/ui";
import { useErrorText } from "@/lib/errors";
import { conversationActionsEnabled } from "@/lib/features";
import { useT } from "@/lib/i18n/provider";
import {
  messaging,
  type ChannelSendInput,
  type MessagingTurn,
  type SendInput,
} from "../services/messaging";
import { isTurnVersionConflict } from "../services/turn-actions";

/**
 * Sends a staff reply. Retries after an uncertain failure reuse the same request key or
 * client_message_id (with the same text and attachments), so the API replays instead of duplicating the message.
 * Attachments are sent on real channels only. A real-channel reply is the agent action send at the turn version
 * shown; when the conversation changed meanwhile (409 TURN_VERSION_CONFLICT) the draft is kept, a toast says so and
 * `onStale` refreshes the conversation so the sale can review it before sending again.
 */
export function useReplySender(args: { tenantID: string; realChannel: boolean; onSent: () => void; onStale: () => void }) {
  const { tenantID, realChannel, onSent, onStale } = args;
  const t = useT();
  const errorText = useErrorText();
  const [body, setBody] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [uncertain, setUncertain] = useState(false);
  const pending = useRef<SendInput | null>(null);
  const pendingChannel = useRef<ChannelSendInput | null>(null);

  function succeeded() {
    setUncertain(false);
    setBody("");
    onSent();
  }

  async function sendSimulated(turn: MessagingTurn) {
    if (!pending.current) {
      pending.current = {
        expected_version: turn.version,
        context_revision: turn.context_revision,
        body: body.trim(),
        request_key: crypto.randomUUID(),
      };
    }
    try {
      await messaging.send(tenantID, turn.id, pending.current);
      pending.current = null;
      succeeded();
    } catch (err) {
      const rejected =
        err instanceof SDKApiError &&
        (err.status === 400 || err.status === 409 || (!uncertain && err.status >= 400 && err.status < 500));
      if (rejected) pending.current = null;
      setUncertain(!rejected);
      setError(errorText(err));
    }
  }

  async function sendChannel(turn: MessagingTurn, attachments: string[]) {
    if (!pendingChannel.current) {
      const text = body.trim();
      pendingChannel.current = {
        client_message_id: crypto.randomUUID(),
        ...(text ? { text } : {}),
        ...(attachments.length ? { attachments } : {}),
        expected_version: turn.version,
        context_revision: turn.context_revision,
      };
    }
    const pendingInput = pendingChannel.current;
    const withAttachments = !!pendingInput.attachments?.length;
    try {
      if (conversationActionsEnabled) {
        await messaging.sendAction(tenantID, turn.id, {
          client_message_id: pendingInput.client_message_id,
          ...(pendingInput.text ? { text: pendingInput.text } : {}),
          ...(pendingInput.attachments ? { attachments: pendingInput.attachments } : {}),
          expected_turn_version: pendingInput.expected_version,
        });
      } else {
        await messaging.sendChannel(tenantID, turn.id, pendingInput);
      }
      pendingChannel.current = null;
      succeeded();
    } catch (err) {
      const rejected = err instanceof SDKApiError && err.status >= 400 && err.status < 500;
      if (rejected) pendingChannel.current = null;
      setUncertain(!rejected);
      if (isTurnVersionConflict(err)) {
        toast.info(t("desk.turnChanged"));
        onStale();
        return;
      }
      // A 409 on a send with attachments may name an attachment that is not ready or too large for the channel.
      setError(
        withAttachments && err instanceof SDKApiError && err.status === 409 && err.message
          ? t("desk.attachments.sendRejected", { detail: err.message })
          : errorText(err),
      );
    }
  }

  /** `attachments` are ready media ids; ignored on a retry, which resends the pending request unchanged. */
  async function send(turn: MessagingTurn, attachments: string[] = []) {
    const files = realChannel ? attachments : [];
    if (busy || (!body.trim() && !files.length && !pendingChannel.current)) return;
    setBusy(true);
    setError("");
    try {
      await (realChannel ? sendChannel(turn, files) : sendSimulated(turn));
    } finally {
      setBusy(false);
    }
  }

  return { body, setBody, busy, error, uncertain, send };
}

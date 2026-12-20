"use client";

import { useState } from "react";
import { toast } from "@hexta/ui";
import { useErrorText } from "@/lib/errors";
import { useT } from "@/lib/i18n/provider";
import { isVersionConflict } from "../services/desk-actions";
import { messaging, type Conversation } from "../services/messaging";
import type { HandoffReason } from "../types";

/**
 * The desk's conversation actions at the versions the desk shows (design 4.2): take a waiting conversation or take it
 * over from the bot (thread action claim), assign a member (owner), release a member's session to the team or return
 * the conversation to the bot. Thread actions carry the conversation version, session actions the session version;
 * when either changed meanwhile (409 THREAD_VERSION_CONFLICT or TURN_VERSION_CONFLICT) the conversation is refreshed
 * and a toast says so instead of an error. Each action returns whether it succeeded.
 */
export function useDeskCommands(args: {
  tenantID: string;
  conversation: Conversation | undefined;
  /** Called after an action changed the conversation (or found it changed). */
  onChanged: () => void;
}) {
  const { tenantID, conversation, onChanged } = args;
  const t = useT();
  const errorText = useErrorText();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function run(action: (current: Conversation) => Promise<unknown>) {
    if (!conversation || busy) return false;
    setBusy(true);
    setError("");
    try {
      await action(conversation);
      onChanged();
      return true;
    } catch (err) {
      if (isVersionConflict(err)) {
        // A colleague, the bot or the customer changed the conversation since it was shown: show it as it is now.
        toast.info(t("desk.turnChanged"));
        onChanged();
      } else {
        setError(errorText(err));
      }
      return false;
    } finally {
      setBusy(false);
    }
  }

  return {
    busy,
    error,
    /** Take a waiting conversation, or take it over from the bot. */
    take: () => run((current) => messaging.claim(tenantID, current.thread)),
    /** Give the conversation to a member of its agent's team (owner). */
    assign: (memberID: string) => run((current) => messaging.assign(tenantID, current.thread, memberID)),
    /** Close the member's session; the conversation waits for the agent's team. */
    release: (reason: HandoffReason) =>
      run((current) =>
        current.turn ? messaging.transfer(tenantID, current.turn, { to: "team", reason }) : Promise.reject(new Error("no session")),
      ),
    /**
     * Back to the agent's bot: a member's session is transferred to the bot (session action); a waiting conversation,
     * which has no session, uses the thread action.
     */
    returnToBot: () =>
      run((current) =>
        current.thread.state === "member" && current.turn?.lifecycle === "open"
          ? messaging.transfer(tenantID, current.turn, { to: "bot" })
          : messaging.returnToBot(tenantID, current.thread),
      ),
  };
}

"use client";

import { useEffect, useRef, useState } from "react";
import { toast } from "@hexta/ui";
import { useErrorText } from "@/lib/errors";
import { useT } from "@/lib/i18n/provider";
import { messaging, type MessagingDetail, type MessagingMessage, type MessagingTurn } from "../services/messaging";
import { isTurnVersionConflict, transferTarget, type AgentDirectory } from "../services/turn-actions";
import type { StreamListener } from "./use-conversation-stream";
import type { HandoffReason, ThreadCommand } from "../types";

/** Newest first by conversation number; time and id only order messages from an API build without numbers. */
function byNewest(a: MessagingMessage, b: MessagingMessage) {
  if (a.thread_seq !== undefined && b.thread_seq !== undefined) return b.thread_seq - a.thread_seq;
  return b.created_at.localeCompare(a.created_at) || b.id.localeCompare(a.id);
}

/** Adds a pushed message once, in number order (pushes may arrive out of order); the same id is never shown twice. */
function appendMessage(current: MessagingDetail, message: MessagingMessage): MessagingDetail {
  if (current.messages.some((row) => row.id === message.id)) return current;
  return { ...current, messages: [message, ...current.messages].sort(byNewest) };
}

/** Replaces the newest page with fresh data while keeping older pages the user already loaded. */
function mergeNewest(current: MessagingDetail, fresh: MessagingDetail): MessagingDetail {
  const older = current.messages.filter((row) => !fresh.messages.some((next) => next.id === row.id));
  return {
    ...fresh,
    messages: [...fresh.messages, ...older].sort(byNewest),
    next_cursor: older.length ? current.next_cursor : fresh.next_cursor,
  };
}

/** At most this many history pages (50 messages each) are fetched for one session jump. */
const maxJumpPages = 40;

/**
 * Loads one conversation with its newest messages, pages older ones and runs turn commands
 * (claim, assign, handoff, return to bot, resolve) as agent actions at the turn version shown; when the turn changed
 * meanwhile (409 TURN_VERSION_CONFLICT) it refreshes the conversation and says so in a toast. Through `subscribe` it also
 * appends messages pushed for this thread the moment they arrive, patches delivery state, and quietly reloads the
 * turn (its version feeds `expected_version`), keeping older pages already loaded.
 */
export function useThread(args: {
  tenantID: string;
  threadID: string;
  /** The signed-in member; their own agent claims turns. */
  userID?: string;
  /** Agents and default team that transfers address; null until loaded. */
  agents: AgentDirectory | null;
  subscribe: (listener: StreamListener) => () => void;
  onChanged: () => void;
}) {
  const { tenantID, threadID, userID, agents, subscribe, onChanged } = args;
  const t = useT();
  const errorText = useErrorText();
  const [detail, setDetail] = useState<MessagingDetail | null>(null);
  const [refresh, setRefresh] = useState(0);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [live, setLive] = useState(0);
  const seenLive = useRef(live);
  // A background poll re-reads the conversation without the loading state, so history does not flicker.
  const quiet = useRef(false);
  useEffect(() => {
    // Pushed updates and background polls reload silently and keep older pages already loaded.
    const silent = seenLive.current !== live || quiet.current;
    seenLive.current = live;
    quiet.current = false;
    const controller = new AbortController();
    async function load() {
      if (!silent) {
        setLoading(true);
        setError("");
      }
      try {
        const result = await messaging.detail(tenantID, threadID, "", controller.signal);
        if (!controller.signal.aborted) setDetail((current) => (silent && current ? mergeNewest(current, result) : result));
      } catch (err) {
        if (!controller.signal.aborted && !silent) setError(errorText(err));
      } finally {
        if (!controller.signal.aborted && !silent) setLoading(false);
      }
    }
    void load();
    return () => controller.abort();
  }, [tenantID, threadID, refresh, live, errorText]);

  const reload = () => setRefresh((v) => v + 1);
  const poll = () => {
    quiet.current = true;
    setRefresh((v) => v + 1);
  };

  useEffect(
    () =>
      subscribe((event) => {
        if (event.type === "resync") return setLive((v) => v + 1);
        if (event.type === "changed") return event.threadID === threadID ? setLive((v) => v + 1) : undefined;
        if (event.type === "message" && event.threadID === threadID) {
          setDetail((current) => (current ? appendMessage(current, event.message) : current));
          setLive((v) => v + 1);
        } else if (event.type === "delivery" && event.threadID === threadID) {
          setDetail((current) =>
            current
              ? {
                  ...current,
                  messages: current.messages.map((row) =>
                    row.id === event.messageID
                      ? { ...row, delivery_status: event.status, delivery_error_reason: event.reason }
                      : row,
                  ),
                }
              : current,
          );
        }
      }),
    [subscribe, threadID],
  );

  /** The agent action a command makes. Null when the agents a transfer addresses are not loaded. */
  function request(turn: MessagingTurn, action: ThreadCommand, assignee: string | null, reason: HandoffReason) {
    if (action === "resolve") return () => messaging.resolve(tenantID, turn);
    const target = agents
      ? transferTarget({
          command: action,
          directory: agents,
          conversation: detail?.agent,
          userID: userID ?? "",
          assignee,
          reason,
          currentReason: turn.needs_human_reason,
        })
      : null;
    return target ? () => messaging.transfer(tenantID, turn, target) : null;
  }

  async function command(action: ThreadCommand, assignee: string | null, reason: HandoffReason) {
    const turn = detail?.conversation.turn;
    if (!turn || busy) return false;
    const run = request(turn, action, assignee, reason);
    if (!run) {
      setError(t("desk.actions.agentsUnavailable"));
      return false;
    }
    setBusy(true);
    setError("");
    try {
      await run();
      reload();
      onChanged();
      return true;
    } catch (err) {
      if (isTurnVersionConflict(err)) {
        // The conversation changed since it was shown (a colleague, the bot or the customer): show it as it is now.
        toast.info(t("desk.turnChanged"));
        reload();
        onChanged();
      } else {
        setError(errorText(err));
      }
      return false;
    } finally {
      setBusy(false);
    }
  }

  async function loadOlder() {
    if (!detail?.next_cursor || busy) return;
    setBusy(true);
    setError("");
    try {
      const result = await messaging.detail(tenantID, threadID, detail.next_cursor);
      setDetail((current) =>
        current
          ? {
              ...current,
              messages: [
                ...current.messages,
                ...result.messages.filter((row) => !current.messages.some((old) => old.id === row.id)),
              ],
              next_cursor: result.next_cursor,
            }
          : current,
      );
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  }

  /**
   * Pages older messages until `messageID` is loaded (or history ends), so the thread can jump to a session's
   * first message. Bounded so a very long history cannot loop indefinitely. Returns whether it is loaded.
   */
  async function loadUntil(messageID: string) {
    if (!detail || busy) return false;
    if (detail.messages.some((row) => row.id === messageID)) return true;
    setBusy(true);
    setError("");
    let messages = detail.messages;
    let cursor = detail.next_cursor;
    try {
      for (let page = 0; cursor && page < maxJumpPages && !messages.some((row) => row.id === messageID); page++) {
        const result = await messaging.detail(tenantID, threadID, cursor);
        const known = new Set(messages.map((row) => row.id));
        messages = [...messages, ...result.messages.filter((row) => !known.has(row.id))];
        cursor = result.next_cursor;
      }
      const loaded = messages;
      const next = cursor;
      setDetail((current) => (current ? { ...current, messages: loaded, next_cursor: next } : current));
      return messages.some((row) => row.id === messageID);
    } catch (err) {
      setError(errorText(err));
      return false;
    } finally {
      setBusy(false);
    }
  }

  return { detail, loading, busy, error, reload, poll, command, loadOlder, loadUntil };
}

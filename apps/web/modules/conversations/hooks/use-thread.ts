"use client";

import { useEffect, useRef, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { messaging, type MessagingDetail, type MessagingMessage } from "../services/messaging";
import type { StreamListener } from "./use-conversation-stream";

/** Newest first by conversation number (thread_seq). */
const byNewest = (a: MessagingMessage, b: MessagingMessage) => b.thread_seq - a.thread_seq;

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
 * Loads one conversation with its newest messages (ordered by thread_seq) and pages older ones. Through `subscribe` it
 * appends messages pushed for this thread the moment they arrive, patches delivery state, and quietly reloads the
 * conversation (its thread and session versions feed the actions), keeping older pages already loaded. The desk
 * actions themselves run in useDeskCommands.
 */
export function useThread(args: {
  tenantID: string;
  threadID: string;
  subscribe: (listener: StreamListener) => () => void;
}) {
  const { tenantID, threadID, subscribe } = args;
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
              ].sort(byNewest),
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
   * Pages older messages until message number `seq` (or an older one) is loaded, or history ends, so the thread can
   * jump to where a session starts. Bounded so a very long history cannot loop indefinitely. Returns whether that
   * position is loaded.
   */
  async function loadUntil(seq: number) {
    if (!detail || busy) return false;
    const reached = (rows: MessagingMessage[], cursor: string) => !cursor || rows.some((row) => row.thread_seq <= seq);
    if (reached(detail.messages, detail.next_cursor)) return true;
    setBusy(true);
    setError("");
    let messages = detail.messages;
    let cursor = detail.next_cursor;
    try {
      for (let page = 0; page < maxJumpPages && !reached(messages, cursor); page++) {
        const result = await messaging.detail(tenantID, threadID, cursor);
        const known = new Set(messages.map((row) => row.id));
        messages = [...messages, ...result.messages.filter((row) => !known.has(row.id))].sort(byNewest);
        cursor = result.next_cursor;
      }
      const loaded = messages;
      const next = cursor;
      setDetail((current) => (current ? { ...current, messages: loaded, next_cursor: next } : current));
      return reached(messages, cursor);
    } catch (err) {
      setError(errorText(err));
      return false;
    } finally {
      setBusy(false);
    }
  }

  return { detail, loading, busy, error, reload, poll, loadOlder, loadUntil };
}

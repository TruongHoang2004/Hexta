"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import type { MessagingDetail } from "../services/messaging";
import { mediaExpiryKey, pendingMediaKey } from "../utils";

/** First re-read after an attachment is seen processing; doubles each round up to the cap. */
const FIRST_DELAY_MS = 2000;
const MAX_DELAY_MS = 30_000;
/** Stop re-reading for a set of processing attachments after this long; Refresh still works. */
const PENDING_WINDOW_MS = 120_000;
/** Re-read this long before presigned URLs expire, so open media keep working links. */
const EXPIRY_LEAD_MS = 30_000;
/** Load errors arriving together (several thumbnails at once) share one re-read. */
const ERROR_DEBOUNCE_MS = 500;
/** One attachment can trigger an error re-read at most this often, so a broken object cannot loop. */
const ERROR_COOLDOWN_MS = 5 * 60_000;

/**
 * Keeps customer media in a loaded conversation current by quietly re-reading it with `poll` (the thread's own
 * silent reload, which aborts an older read so a stale response never replaces newer state):
 * - while attachments are processing: after 2s, 4s, 8s… (capped at 30s), for at most two minutes per pending set;
 * - shortly before presigned URLs expire, and once when an expiry has already passed;
 * - when an image or video fails to load (`onMediaError`), debounced and limited per attachment.
 * Every timer is cleared on unmount; the thread panel remounts per conversation.
 */
export function useMediaRefresh({ detail, poll }: { detail: MessagingDetail | null; poll: () => void }) {
  const refetch = useRef(poll);
  useEffect(() => {
    refetch.current = poll;
  });

  const pending = pendingMediaKey(detail);
  const [round, setRound] = useState(0);
  const backoff = useRef<{ key: string; startedAt: number; attempt: number } | null>(null);
  useEffect(() => {
    if (!pending) {
      backoff.current = null;
      return;
    }
    const now = Date.now();
    if (backoff.current?.key !== pending) backoff.current = { key: pending, startedAt: now, attempt: 0 };
    const state = backoff.current;
    if (now - state.startedAt >= PENDING_WINDOW_MS) return;
    const delay = Math.min(FIRST_DELAY_MS * 2 ** state.attempt, MAX_DELAY_MS);
    const timer = setTimeout(() => {
      state.attempt++;
      refetch.current();
      // Schedules the next round even when this read fails or returns the same pending set.
      setRound((value) => value + 1);
    }, delay);
    return () => clearTimeout(timer);
  }, [pending, round]);

  const expiries = mediaExpiryKey(detail);
  // Latest expiry already re-read for: older pages are not re-read by `poll`, so their past expiries must not loop.
  const handledExpiry = useRef(0);
  useEffect(() => {
    if (!expiries) return;
    const now = Date.now();
    const times = expiries.split(",").map(Number);
    const due = times.filter((at) => at - EXPIRY_LEAD_MS <= now && at > handledExpiry.current);
    if (due.length) {
      handledExpiry.current = Math.max(...due);
      refetch.current();
      return;
    }
    const next = times.find((at) => at - EXPIRY_LEAD_MS > now);
    if (next === undefined) return;
    const timer = setTimeout(() => {
      handledExpiry.current = next;
      refetch.current();
    }, next - EXPIRY_LEAD_MS - now);
    return () => clearTimeout(timer);
  }, [expiries]);

  const lastErrorRead = useRef(new Map<string, number>());
  const errorTimer = useRef<ReturnType<typeof setTimeout> | null>(null);
  useEffect(
    () => () => {
      if (errorTimer.current) clearTimeout(errorTimer.current);
    },
    [],
  );
  const onMediaError = useCallback((mediaID: string) => {
    const now = Date.now();
    const last = lastErrorRead.current.get(mediaID);
    if (last !== undefined && now - last < ERROR_COOLDOWN_MS) return;
    lastErrorRead.current.set(mediaID, now);
    if (errorTimer.current) return;
    errorTimer.current = setTimeout(() => {
      errorTimer.current = null;
      refetch.current();
    }, ERROR_DEBOUNCE_MS);
  }, []);

  return { onMediaError };
}

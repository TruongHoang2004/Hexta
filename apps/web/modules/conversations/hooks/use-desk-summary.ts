"use client";

import { useEffect, useState } from "react";
import { messaging, type MessagingSummary } from "../services/messaging";

/** How often the desk re-reads the summary while the tab is visible. */
const POLL_MS = 30_000;

/**
 * Tenant-wide desk counts (waiting for staff, bot answers waiting for review), polled while the page is visible and
 * reloaded whenever `refresh` changes. `null` while unknown; a failed poll keeps the last known counts.
 */
export function useDeskSummary(tenantID: string, refresh: number): MessagingSummary | null {
  const [summary, setSummary] = useState<MessagingSummary | null>(null);
  useEffect(() => {
    if (!tenantID) return;
    let controller: AbortController | null = null;
    async function load() {
      if (document.visibilityState === "hidden") return;
      controller?.abort();
      const current = new AbortController();
      controller = current;
      try {
        const result = await messaging.summary(tenantID, current.signal);
        if (!current.signal.aborted) setSummary(result);
      } catch {
        // Polling is best effort; the list and its errors stay authoritative.
      }
    }
    void load();
    const timer = window.setInterval(() => void load(), POLL_MS);
    const onVisible = () => {
      if (document.visibilityState === "visible") void load();
    };
    document.addEventListener("visibilitychange", onVisible);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisible);
      controller?.abort();
    };
  }, [tenantID, refresh]);
  return summary;
}

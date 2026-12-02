"use client";

import { useEffect, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { quickReplies } from "../services/quick-replies";
import type { QuickReply } from "../types";

/** The tenant's quick replies, ordered by title. Reloads when `revision` changes; `enabled` defers the first load. */
export function useQuickReplies(tenantID: string, revision = 0, enabled = true) {
  const errorText = useErrorText();
  const [rows, setRows] = useState<QuickReply[]>([]);
  const [loading, setLoading] = useState(enabled);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!tenantID || !enabled) return;
    const abort = new AbortController();
    async function load() {
      setLoading(true);
      setError("");
      try {
        const items = await quickReplies.list(tenantID, abort.signal);
        if (abort.signal.aborted) return;
        setRows(items);
        setLoaded(true);
      } catch (err) {
        if (!abort.signal.aborted) setError(errorText(err));
      } finally {
        if (!abort.signal.aborted) setLoading(false);
      }
    }
    void load();
    return () => abort.abort();
  }, [tenantID, revision, enabled, errorText]);

  return { rows, loading, loaded, error };
}

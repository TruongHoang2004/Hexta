"use client";

import { useEffect, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { publishingLibrary } from "../services/library";
import type { LibraryItem } from "../types";

/** Library items matching the view, plus a runner for changes. */
export function useLibrary(tenantID: string, archived: boolean, search: string) {
  const errorText = useErrorText();
  const key = [tenantID, archived, search].join("|");
  const [result, setResult] = useState<{ key: string; items: LibraryItem[] }>({ key: "", items: [] });
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    // Typing should not send a request per letter.
    const timer = setTimeout(() => {
      publishingLibrary
        .list(tenantID, { archived, q: search }, abort.signal)
        .then((items) => {
          if (!abort.signal.aborted) setResult({ key, items });
        })
        .catch((err: unknown) => {
          if (!abort.signal.aborted) setError(errorText(err));
        });
    }, 250);
    return () => {
      clearTimeout(timer);
      abort.abort();
    };
  }, [tenantID, archived, search, key, revision, errorText]);

  /** Runs a change and reloads; resolves to whether it succeeded. */
  async function run(change: () => Promise<unknown>): Promise<boolean> {
    setBusy(true);
    setError("");
    try {
      await change();
      return true;
    } catch (err) {
      setError(errorText(err));
      return false;
    } finally {
      setRevision((v) => v + 1);
      setBusy(false);
    }
  }

  return { items: result.key === key ? result.items : null, error, busy, run };
}

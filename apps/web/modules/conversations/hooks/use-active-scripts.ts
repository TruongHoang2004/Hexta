"use client";

import { useEffect, useState } from "react";
import { scriptsApi, type ScriptSummary } from "@/modules/scripts";

/**
 * The workspace's active scripts a playbook rule can answer with (first page of 20). A failed read leaves the list
 * empty: the rule editor then shows the stored script ID and the API still validates it.
 */
export function useActiveScripts(tenantID: string): ScriptSummary[] {
  const [items, setItems] = useState<ScriptSummary[]>([]);
  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    scriptsApi.list(tenantID, "active", 1, abort.signal).then(
      (page) => {
        if (!abort.signal.aborted) setItems(page.items);
      },
      () => undefined,
    );
    return () => abort.abort();
  }, [tenantID]);
  return items;
}

"use client";

import { useEffect, useState } from "react";
import { botPlaybooks } from "../services/bot-playbooks";

/** The tenant's knowledge tags (product categories and document tags); empty until loaded or if loading fails. */
export function useKnowledgeTags(tenantID: string): string[] {
  const [tags, setTags] = useState<string[]>([]);
  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    botPlaybooks.knowledgeTags(tenantID, abort.signal).then(
      (value) => {
        if (!abort.signal.aborted) setTags(value);
      },
      () => undefined,
    );
    return () => abort.abort();
  }, [tenantID]);
  return tags;
}

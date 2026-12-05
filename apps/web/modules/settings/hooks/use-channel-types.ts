"use client";

import { useEffect, useState } from "react";
import { listChannelTypes } from "../services/channels";
import type { ChannelType } from "../types";

/** The API's channel types; empty while loading or when they cannot be read (callers fall back to built-in types). */
export function useChannelTypes() {
  const [types, setTypes] = useState<ChannelType[]>([]);
  useEffect(() => {
    const abort = new AbortController();
    listChannelTypes(abort.signal)
      .then((items) => {
        if (!abort.signal.aborted) setTypes(items);
      })
      .catch(() => {
        // Non-blocking: the dialog keeps the built-in list.
      });
    return () => abort.abort();
  }, []);
  return types;
}

"use client";

import { useEffect, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { publishingPosts } from "../services/posts";
import type { ChannelAccess } from "../types";

/** The channels the person can see; null while loading. */
export function usePublishingAccess(tenantID: string) {
  const errorText = useErrorText();
  const [state, setState] = useState<{ tenant: string; channels: ChannelAccess[] | null; error: string }>({
    tenant: "",
    channels: null,
    error: "",
  });
  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    publishingPosts
      .access(tenantID, abort.signal)
      .then((channels) => {
        if (!abort.signal.aborted) setState({ tenant: tenantID, channels, error: "" });
      })
      .catch((err: unknown) => {
        if (!abort.signal.aborted) setState({ tenant: tenantID, channels: null, error: errorText(err) });
      });
    return () => abort.abort();
  }, [tenantID, errorText]);
  // Another workspace's answer is never shown.
  return state.tenant === tenantID ? state : { tenant: tenantID, channels: null, error: "" };
}

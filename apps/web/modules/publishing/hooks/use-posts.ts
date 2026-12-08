"use client";

import { useCallback, useEffect, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { publishingPosts, type PostQuery } from "../services/posts";
import type { Post } from "../types";
import { inFlight } from "../utils";

const refreshMillis = 5000;

/** Posts matching a query, refreshed while any of them is being published, plus a runner for changes. */
export function usePosts(tenantID: string, { status, from, to }: PostQuery) {
  const errorText = useErrorText();
  const key = [tenantID, status, from, to].join("|");
  const [result, setResult] = useState<{ key: string; posts: Post[] }>({ key: "", posts: [] });
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);
  const reload = useCallback(() => setRevision((v) => v + 1), []);

  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    publishingPosts
      .list(tenantID, { status, from, to }, abort.signal)
      .then((posts) => {
        if (abort.signal.aborted) return;
        setResult({ key, posts });
        if (posts.some((post) => inFlight(post, Date.now()))) timer = setTimeout(reload, refreshMillis);
      })
      .catch((err: unknown) => {
        if (!abort.signal.aborted) setError(errorText(err));
      });
    return () => {
      abort.abort();
      clearTimeout(timer);
    };
  }, [tenantID, status, from, to, key, revision, reload, errorText]);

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
      reload();
      setBusy(false);
    }
  }

  return { posts: result.key === key ? result.posts : null, error, busy, run, reload };
}

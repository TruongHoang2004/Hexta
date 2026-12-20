"use client";

import { useEffect, useReducer, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { statistics } from "../services/statistics";
import type { Statistics, StatsFilter } from "../types";
import { browserTimeZone, statsRange } from "../utils";

interface State {
  data: Statistics | null;
  loading: boolean;
  error: string;
}

type Action = { type: "start" } | { type: "idle" } | { type: "done"; data: Statistics } | { type: "failed"; error: string };

function reducer(state: State, action: Action): State {
  switch (action.type) {
    case "start":
      return { ...state, loading: true, error: "" };
    case "idle":
      // Nothing to load (an incomplete custom range): a request that was in flight has been cancelled.
      return { ...state, loading: false, error: "" };
    case "done":
      return { data: action.data, loading: false, error: "" };
    case "failed":
      return { ...state, loading: false, error: action.error };
  }
}

/**
 * Loads the statistics for the filter. The previous figures stay on screen while a new filter loads, and an older
 * response never replaces a newer one. A custom range that is not valid yet loads nothing.
 */
export function useStatistics(tenantID: string, filter: StatsFilter) {
  const errorText = useErrorText();
  const [revision, setRevision] = useState(0);
  const [state, dispatch] = useReducer(reducer, { data: null, loading: true, error: "" });
  const { period, from, to, connectionID, botID } = filter;

  useEffect(() => {
    if (!tenantID) return;
    const range = statsRange({ period, from, to, connectionID, botID }, new Date());
    if (!range) {
      dispatch({ type: "idle" });
      return;
    }
    const abort = new AbortController();
    dispatch({ type: "start" });
    const query = {
      ...range,
      tz: browserTimeZone(),
      ...(connectionID ? { connection_id: connectionID } : {}),
      ...(botID ? { bot_id: botID } : {}),
    };
    statistics
      .read(tenantID, query, abort.signal)
      .then((data) => {
        if (!abort.signal.aborted) dispatch({ type: "done", data });
      })
      .catch((err: unknown) => {
        if (!abort.signal.aborted) dispatch({ type: "failed", error: errorText(err) });
      });
    return () => abort.abort();
  }, [tenantID, period, from, to, connectionID, botID, revision, errorText]);

  return { ...state, reload: () => setRevision((value) => value + 1) };
}

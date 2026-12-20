"use client";

import { useEffect, useRef, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { messaging, type Conversation, type InboxSort } from "../services/messaging";
import type { DeskFilter } from "../types";

/**
 * One page of desk conversations for a filter and, optionally, one agent; reloaded whenever `refresh` changes. A
 * change of `live` (a realtime hint) reloads quietly, without the loading state, and only on the first page so paging
 * is stable.
 */
export function useInboxConversations(tenantID: string, refresh: number, live: number) {
  const errorText = useErrorText();
  const [filter, setFilterState] = useState<DeskFilter>("all");
  // "" lists every agent's conversations.
  const [agentID, setAgentState] = useState("");
  const [sort, setSortState] = useState<InboxSort>("priority");
  const [cursor, setCursor] = useState("");
  const [next, setNext] = useState("");
  const [rows, setRows] = useState<Conversation[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const seenLive = useRef(live);
  useEffect(() => {
    if (!tenantID) return;
    const silent = seenLive.current !== live;
    seenLive.current = live;
    if (silent && cursor) return;
    const controller = new AbortController();
    async function load() {
      if (!silent) {
        setLoading(true);
        setError("");
      }
      try {
        const result = await messaging.list(tenantID, { filter, agentID, sort, cursor }, controller.signal);
        if (!controller.signal.aborted) {
          setRows(result.items);
          setNext(result.next_cursor);
        }
      } catch (err) {
        if (!controller.signal.aborted && !silent) setError(errorText(err));
      } finally {
        if (!controller.signal.aborted && !silent) setLoading(false);
      }
    }
    void load();
    return () => controller.abort();
  }, [tenantID, filter, agentID, sort, cursor, refresh, live, errorText]);
  /** Changing the filter always returns to the first page. */
  function setFilter(value: DeskFilter) {
    setFilterState(value);
    setCursor("");
  }
  /** Changing the agent returns to the first page too. */
  function setAgent(value: string) {
    setAgentState(value);
    setCursor("");
  }
  /** Changing the order also returns to the first page (cursors belong to one order). */
  function setSort(value: InboxSort) {
    setSortState(value);
    setCursor("");
  }
  return {
    rows,
    loading,
    error,
    filter,
    setFilter,
    agentID,
    setAgent,
    sort,
    setSort,
    hasPrevious: !!cursor,
    hasNext: !!next,
    firstPage: () => setCursor(""),
    nextPage: () => setCursor(next),
  };
}

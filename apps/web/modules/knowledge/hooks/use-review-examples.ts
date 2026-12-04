"use client";

import { useEffect, useState } from "react";
import { isConflict, useErrorText } from "@/lib/errors";
import { reviewExamples } from "../services/review-examples";
import type { ReviewExample, ReviewOutcome, ReviewPriority, ReviewSort } from "../types";

/** Paged review examples with an outcome filter and an order; the owner changes priority or deletes. */
export function useReviewExamples(tenantID: string) {
  const errorText = useErrorText();
  const [page, setPage] = useState(1);
  const [outcome, setOutcomeState] = useState<ReviewOutcome | "">("");
  const [sort, setSortState] = useState<ReviewSort>("priority");
  const [rows, setRows] = useState<ReviewExample[]>([]);
  const [total, setTotal] = useState(0);
  const [canManage, setCanManage] = useState(false);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  const [deleting, setDeleting] = useState<ReviewExample | null>(null);

  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    async function load() {
      setLoading(true);
      try {
        const data = await reviewExamples.list(tenantID, { page, outcome, sort }, abort.signal);
        if (abort.signal.aborted) return;
        setRows(data.items);
        setTotal(data.total);
        setCanManage(data.can_manage);
        setError("");
      } catch (err) {
        if (!abort.signal.aborted) setError(errorText(err));
      } finally {
        if (!abort.signal.aborted) setLoading(false);
      }
    }
    void load();
    return () => abort.abort();
  }, [tenantID, page, outcome, sort, revision, errorText]);

  async function change(action: () => Promise<unknown>) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await action();
    } catch (err) {
      // A 409 means someone else changed the example: show it and reload the current state.
      setError(errorText(err));
      if (!isConflict(err)) return;
    } finally {
      setBusy(false);
      setRevision((value) => value + 1);
    }
  }

  return {
    page,
    setPage,
    outcome,
    setOutcome: (value: ReviewOutcome | "") => {
      setOutcomeState(value);
      setPage(1);
    },
    sort,
    setSort: (value: ReviewSort) => {
      setSortState(value);
      setPage(1);
    },
    rows,
    total,
    canManage,
    loading,
    busy,
    error,
    deleting,
    askDelete: setDeleting,
    setPriority: (example: ReviewExample, priority: ReviewPriority) =>
      change(() => reviewExamples.setPriority(tenantID, example, priority)),
    confirmDelete: () => {
      const example = deleting;
      setDeleting(null);
      if (example) void change(() => reviewExamples.remove(tenantID, example));
    },
  };
}

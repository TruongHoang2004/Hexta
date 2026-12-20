"use client";

import { useEffect, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { statistics } from "../services/statistics";
import type { StatsOption } from "../types";

/** Channel connections and bots the filters can pick. A failure leaves the lists empty and is reported once. */
export function useStatisticsOptions(tenantID: string) {
  const errorText = useErrorText();
  const [connections, setConnections] = useState<StatsOption[]>([]);
  const [bots, setBots] = useState<StatsOption[]>([]);
  const [error, setError] = useState("");
  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    Promise.all([statistics.connections(tenantID, abort.signal), statistics.bots(tenantID, abort.signal)])
      .then(([c, b]) => {
        if (abort.signal.aborted) return;
        setConnections(c);
        setBots(b);
      })
      .catch((err: unknown) => {
        if (!abort.signal.aborted) setError(errorText(err));
      });
    return () => abort.abort();
  }, [tenantID, errorText]);
  return { connections, bots, error };
}

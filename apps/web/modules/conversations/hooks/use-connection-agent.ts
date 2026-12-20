"use client";

import { useEffect, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { agentsApi, routingAgent, type Agent } from "../services/agents";

/**
 * The routing agents of the tenant and the agent each channel connection answers with (EPIC-013 R3), for the channels
 * screen. `set` points a connection at another agent (owner only; the API authorizes).
 */
export function useConnectionAgents(tenantID: string) {
  const errorText = useErrorText();
  const [agents, setAgents] = useState<Agent[]>([]);
  const [revision, setRevision] = useState(0);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");

  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    agentsApi
      .agents(tenantID, abort.signal)
      .then((rows) => {
        if (!abort.signal.aborted) setAgents(rows.filter(routingAgent));
      })
      .catch((err) => {
        if (!abort.signal.aborted) setError(errorText(err));
      });
    return () => abort.abort();
  }, [tenantID, revision, errorText]);

  /** The agent of a connection: the one listing it, else the default agent. */
  function agentOf(connection: string): Agent | undefined {
    return agents.find((agent) => agent.connection_ids.includes(connection)) ?? agents.find((agent) => agent.is_default);
  }

  async function set(connection: string, agentID: string): Promise<boolean> {
    if (busy) return false;
    setBusy(connection);
    setError("");
    try {
      await agentsApi.setConnectionAgent(tenantID, connection, agentID);
      setRevision((value) => value + 1);
      return true;
    } catch (err) {
      setError(errorText(err));
      return false;
    } finally {
      setBusy("");
    }
  }

  return { agents, agentOf, set, busy, error };
}

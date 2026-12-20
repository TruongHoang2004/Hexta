"use client";

import { useEffect, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { listAllConnections, type ChannelConnection } from "@/modules/settings";
import { sdk } from "@/lib/sdk";
import { agentsApi, routingAgent, type Agent, type Bot, type Person, type Team } from "../services/agents";
import { people } from "../services/agent-forms";

export interface AgentsData {
  /** Bot and team agents (the routing agents), default first. */
  agents: Agent[];
  bots: Bot[];
  teams: Team[];
  /** Members a team can hold. */
  people: Person[];
  /** Channel connections by id, for naming an agent's channels; empty when they could not be read. */
  connections: Record<string, ChannelConnection>;
}

const empty: AgentsData = { agents: [], bots: [], teams: [], people: [], connections: {} };

/** Routing agents, bots, teams, members and channel names of the tenant; reloads when `revision` changes. */
export function useAgents(tenantID: string, revision: number) {
  const errorText = useErrorText();
  const [data, setData] = useState<AgentsData>(empty);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    async function load() {
      setLoading(true);
      setError("");
      try {
        const [agents, bots, teams, connections, members] = await Promise.all([
          agentsApi.agents(tenantID, abort.signal),
          agentsApi.bots(tenantID, abort.signal),
          agentsApi.teams(tenantID, abort.signal),
          listAllConnections(tenantID, abort.signal),
          sdk.identity.getUsers(tenantID),
        ]);
        if (abort.signal.aborted) return;
        const routing = agents.filter(routingAgent).sort((a, b) => Number(b.is_default) - Number(a.is_default));
        setData({
          agents: routing,
          bots,
          teams,
          people: people(agents, members),
          connections: Object.fromEntries((connections ?? []).map((c) => [c.id, c])),
        });
      } catch (err) {
        if (!abort.signal.aborted) setError(errorText(err));
      } finally {
        if (!abort.signal.aborted) setLoading(false);
      }
    }
    void load();
    return () => abort.abort();
  }, [tenantID, revision, errorText]);

  return { data, loading, error };
}

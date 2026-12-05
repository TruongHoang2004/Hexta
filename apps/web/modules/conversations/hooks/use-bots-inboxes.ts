"use client";

import { useEffect, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { listAllConnections, type ChannelConnection } from "@/modules/settings";
import { sdk } from "@/lib/sdk";
import { botsInboxes, type Bot, type Inbox, type Responder, type Team } from "../services/bots-inboxes";
import { responders } from "../services/bot-inbox-forms";

export interface BotsInboxesData {
  bots: Bot[];
  inboxes: Inbox[];
  teams: Team[];
  /** Bots and members an inbox can name, by agent id. */
  responders: Responder[];
  /** Channel connections by id, for naming an inbox's channels; empty when they could not be read. */
  connections: Record<string, ChannelConnection>;
}

const empty: BotsInboxesData = { bots: [], inboxes: [], teams: [], responders: [], connections: {} };

/** Bots, inboxes, teams and channel names of the tenant; reloads when `revision` changes. */
export function useBotsInboxes(tenantID: string, revision: number) {
  const errorText = useErrorText();
  const [data, setData] = useState<BotsInboxesData>(empty);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    async function load() {
      setLoading(true);
      setError("");
      try {
        const [bots, inboxes, teams, connections, agents, members] = await Promise.all([
          botsInboxes.bots(tenantID, abort.signal),
          botsInboxes.inboxes(tenantID, abort.signal),
          botsInboxes.teams(tenantID, abort.signal),
          listAllConnections(tenantID, abort.signal),
          botsInboxes.agents(tenantID, abort.signal),
          sdk.identity.getUsers(tenantID),
        ]);
        if (abort.signal.aborted) return;
        setData({
          bots,
          inboxes,
          teams,
          responders: responders(bots, agents, members),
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

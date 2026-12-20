"use client";

import { useEffect, useState } from "react";
import { agentsApi } from "../services/agents";
import { deskDirectory, type DeskDirectory } from "../services/desk-actions";

/**
 * Loads the tenant's agents and teams for the desk: agent names on conversation rows and the agent filter, and each
 * team's members for take and assign. Reloads when `refresh` changes (the desk bumps it after every change), keeping
 * the last good value meanwhile. Null before the first load succeeds; the desk then shows no agent names and leaves
 * team checks to the API.
 */
export function useDeskDirectory(tenantID: string, refresh: number): DeskDirectory | null {
  const [directory, setDirectory] = useState<{ tenantID: string; value: DeskDirectory } | null>(null);
  useEffect(() => {
    if (!tenantID) return;
    const controller = new AbortController();
    Promise.all([agentsApi.agents(tenantID, controller.signal), agentsApi.teams(tenantID, controller.signal)])
      .then(([agents, teams]) => {
        if (!controller.signal.aborted) setDirectory({ tenantID, value: deskDirectory(agents, teams) });
      })
      .catch(() => undefined);
    return () => controller.abort();
  }, [tenantID, refresh]);
  return directory?.tenantID === tenantID ? directory.value : null;
}

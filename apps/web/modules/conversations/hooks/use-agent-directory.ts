"use client";

import { useEffect, useState } from "react";
import { conversationActionsEnabled } from "@/lib/features";
import { messaging } from "../services/messaging";
import type { AgentDirectory } from "../services/turn-actions";

/**
 * Loads the tenant's agents and default team so desk commands can address transfers (agent actions); reloads when
 * `refresh` changes (the desk bumps it after every change), keeping the last good value meanwhile. Null before the
 * first load succeeds or when the desk uses the legacy routes; a command that needs it then shows an error.
 */
export function useAgentDirectory(tenantID: string, refresh: number): AgentDirectory | null {
  const [directory, setDirectory] = useState<{ tenantID: string; value: AgentDirectory } | null>(null);
  useEffect(() => {
    if (!conversationActionsEnabled) return;
    const controller = new AbortController();
    messaging
      .agentDirectory(tenantID, controller.signal)
      .then((value) => {
        if (!controller.signal.aborted) setDirectory({ tenantID, value });
      })
      .catch(() => undefined);
    return () => controller.abort();
  }, [tenantID, refresh]);
  return directory?.tenantID === tenantID ? directory.value : null;
}

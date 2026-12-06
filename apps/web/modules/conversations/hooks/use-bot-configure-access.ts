"use client";

import { useEffect, useState } from "react";
import { botConfigurePermissions, type BotConfigureAccess } from "../services/bot-playbooks";

/** What the caller may do with bot playbooks; until it loads (or if it fails) nothing is editable. */
export function useBotConfigureAccess(tenantID: string): BotConfigureAccess {
  const [access, setAccess] = useState<BotConfigureAccess>({ can_configure: false, owner: false });
  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    botConfigurePermissions.me(tenantID, abort.signal).then(
      (value) => {
        if (!abort.signal.aborted) setAccess(value);
      },
      () => undefined,
    );
    return () => abort.abort();
  }, [tenantID]);
  return access;
}

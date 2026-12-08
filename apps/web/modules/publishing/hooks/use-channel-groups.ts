"use client";

import { useEffect, useState } from "react";
import type { TenantMember } from "@hexta/sdk";
import { useErrorText } from "@/lib/errors";
import { sdk } from "@/lib/sdk";
import { channelGroups } from "../services/groups";
import type { ChannelGroup, ChannelGroups, GroupInput } from "../types";

/** Channel groups with the channels and members they can hold, plus save and delete. */
export function useChannelGroups(tenantID: string) {
  const errorText = useErrorText();
  const [data, setData] = useState<ChannelGroups | null>(null);
  const [members, setMembers] = useState<TenantMember[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    if (!tenantID) return;
    const abort = new AbortController();
    async function load() {
      try {
        const result = await channelGroups.list(tenantID, abort.signal);
        const users = result.can_manage ? await sdk.identity.getUsers(tenantID) : [];
        if (abort.signal.aborted) return;
        setData(result);
        setMembers(users);
      } catch (err) {
        if (!abort.signal.aborted) setError(errorText(err));
      }
    }
    void load();
    return () => abort.abort();
  }, [tenantID, revision, errorText]);

  /** Runs a change and reloads; resolves to whether it succeeded. */
  async function run(change: () => Promise<void>): Promise<boolean> {
    setBusy(true);
    setError("");
    try {
      await change();
      return true;
    } catch (err) {
      setError(errorText(err));
      return false;
    } finally {
      setRevision((v) => v + 1);
      setBusy(false);
    }
  }

  return {
    data,
    members,
    error,
    busy,
    save: (input: GroupInput, existing?: ChannelGroup) => run(() => channelGroups.save(tenantID, input, existing)),
    remove: (group: ChannelGroup) => run(() => channelGroups.remove(tenantID, group)),
  };
}

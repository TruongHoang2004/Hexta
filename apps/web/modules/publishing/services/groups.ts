import { sdk } from "@/lib/sdk";
import type { ChannelGroup, ChannelGroups, GroupInput } from "../types";

const base = (tenant: string) => `/api/v1/tenants/${tenant}/publishing/groups`;

/** Channel group endpoints; the API authorizes every call. */
export const channelGroups = {
  async list(tenant: string, signal?: AbortSignal): Promise<ChannelGroups> {
    const res = await sdk.client.get<{ data: ChannelGroups }>(base(tenant), { signal });
    return res.data.data;
  },
  /** Creates the group, or replaces the one passed; a stale version is rejected with 409. */
  async save(tenant: string, input: GroupInput, existing?: ChannelGroup): Promise<void> {
    if (existing) {
      await sdk.client.put(`${base(tenant)}/${existing.id}`, { ...input, expected_version: existing.version });
    } else {
      await sdk.client.post(base(tenant), input);
    }
  },
  async remove(tenant: string, group: ChannelGroup): Promise<void> {
    await sdk.client.delete(`${base(tenant)}/${group.id}`, { params: { expected_version: group.version } });
  },
};

import { sdk } from "@/lib/sdk";
import type { QuickReply, QuickReplyInput } from "../types";

const base = (tenant: string) => `/api/v1/tenants/${tenant}/quick-replies`;

/** Quick reply endpoints; every member reads, only the owner writes, and the API authorizes every call. */
export const quickReplies = {
  async list(tenant: string, signal?: AbortSignal): Promise<QuickReply[]> {
    const res = await sdk.client.get<{ data: { items: QuickReply[] } }>(base(tenant), { signal });
    return res.data.data.items;
  },
  async create(tenant: string, input: QuickReplyInput): Promise<QuickReply> {
    const res = await sdk.client.post<{ data: QuickReply }>(base(tenant), input);
    return res.data.data;
  },
  /** expected_version is the version last read; a stale version is rejected with 409. */
  async update(tenant: string, reply: QuickReply, input: QuickReplyInput): Promise<QuickReply> {
    const res = await sdk.client.put<{ data: QuickReply }>(`${base(tenant)}/${reply.id}`, {
      ...input,
      expected_version: reply.version,
    });
    return res.data.data;
  },
  async remove(tenant: string, reply: QuickReply): Promise<void> {
    await sdk.client.delete(`${base(tenant)}/${reply.id}`, { params: { expected_version: reply.version } });
  },
};

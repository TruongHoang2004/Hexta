import { sdk } from "@/lib/sdk";
import type { LibraryInput, LibraryItem } from "../types";

const base = (tenant: string) => `/api/v1/tenants/${tenant}/publishing/library`;

export const publishingLibrary = {
  async list(tenant: string, query: { archived: boolean; q: string }, signal?: AbortSignal): Promise<LibraryItem[]> {
    const res = await sdk.client.get<{ data: { items: LibraryItem[] } }>(base(tenant), { params: query, signal });
    return res.data.data.items;
  },
  /** Creates the item, or replaces the one passed; a stale version is rejected with 409. */
  async save(tenant: string, input: LibraryInput, existing?: LibraryItem): Promise<void> {
    if (existing) {
      await sdk.client.put(`${base(tenant)}/${existing.id}`, { ...input, expected_version: existing.version });
    } else {
      await sdk.client.post(base(tenant), input);
    }
  },
  async restore(tenant: string, item: LibraryItem): Promise<void> {
    await sdk.client.post(`${base(tenant)}/${item.id}/restore`, { expected_version: item.version });
  },
  async remove(tenant: string, item: LibraryItem): Promise<void> {
    await sdk.client.delete(`${base(tenant)}/${item.id}`, { params: { expected_version: item.version } });
  },
};

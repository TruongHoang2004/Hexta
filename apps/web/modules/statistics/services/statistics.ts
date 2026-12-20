import { sdk } from "@/lib/sdk";
import type { Statistics, StatsOption } from "../types";

export interface StatisticsQuery {
  /** RFC3339 instants of the half-open interval [from, to). */
  from: string;
  to: string;
  /** IANA time zone that cuts day buckets. */
  tz: string;
  connection_id?: string;
  bot_id?: string;
}

const base = (tenant: string) => `/api/v1/tenants/${tenant}`;

/** Statistics and the lists behind its filters; every member may read them. */
export const statistics = {
  async read(tenant: string, query: StatisticsQuery, signal?: AbortSignal): Promise<Statistics> {
    const res = await sdk.client.get<{ data: Statistics }>(`${base(tenant)}/statistics`, { params: query, signal });
    return res.data.data;
  },
  /** Channel connections the filter can pick, labelled "Facebook · Page name". */
  async connections(tenant: string, signal?: AbortSignal): Promise<StatsOption[]> {
    const res = await sdk.client.get<{ data: { connections: { id: string; platform: string; account_name: string; account_username?: string }[] } }>(
      `${base(tenant)}/connections`,
      { signal },
    );
    return res.data.data.connections.map((row) => ({
      id: row.id,
      label: `${row.platform} · ${row.account_name || row.account_username || row.id.slice(0, 8)}`,
    }));
  },
  async bots(tenant: string, signal?: AbortSignal): Promise<StatsOption[]> {
    const res = await sdk.client.get<{ data: { items: { id: string; name: string }[] } }>(`${base(tenant)}/bots`, { signal });
    return res.data.data.items.map((row) => ({ id: row.id, label: row.name }));
  },
};

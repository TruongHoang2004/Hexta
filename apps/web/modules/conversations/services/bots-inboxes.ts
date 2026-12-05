import { sdk } from "@/lib/sdk";

/** Bot kinds: a member (person), the AI runtime, or the tenant's scripts. */
export type BotKind = "person" | "ai" | "script";

/** A bot of the tenant (agent conversation P7b): its agent's state applies to every inbox in inbox_ids. */
export interface Bot {
  id: string;
  name: string;
  brain: "ai" | "script";
  /** How the bot produces replies (channel routing plan A1); a bot that is not a person has kind = brain. */
  kind: BotKind;
  is_default: boolean;
  agent_id: string;
  enabled: boolean;
  review_required: boolean;
  inbox_ids: string[];
}

/** An inbox: a set of channel connections answered by one bot (first_agent_id) or, without one, by its team. */
export interface Inbox {
  id: string;
  name: string;
  is_default: boolean;
  first_agent_id: string | null;
  fallback_team_id: string;
  turn_inactivity_minutes: number;
  connection_ids: string[];
}

export interface Team {
  id: string;
  name: string;
  is_default: boolean;
}

export interface BotInput {
  name: string;
  brain: "ai" | "script";
  enabled: boolean;
  review_required: boolean;
}

export interface InboxInput {
  name: string;
  /** Empty: no bot, conversations go straight to the fallback team. */
  bot_id: string;
  fallback_team_id: string;
  turn_inactivity_minutes: number;
}

const base = (tenant: string) => `/api/v1/tenants/${tenant}`;

/** Bot and inbox endpoints; every member reads, only the owner writes, and the API authorizes every call. */
export const botsInboxes = {
  async bots(tenant: string, signal?: AbortSignal): Promise<Bot[]> {
    const res = await sdk.client.get<{ data: { items: Bot[] } }>(`${base(tenant)}/bots`, { signal });
    return res.data.data.items;
  },
  async inboxes(tenant: string, signal?: AbortSignal): Promise<Inbox[]> {
    const res = await sdk.client.get<{ data: { items: Inbox[] } }>(`${base(tenant)}/inboxes`, { signal });
    return res.data.data.items;
  },
  async teams(tenant: string, signal?: AbortSignal): Promise<Team[]> {
    const res = await sdk.client.get<{ data: { items: Team[] } }>(`${base(tenant)}/teams`, { signal });
    return res.data.data.items;
  },
  async createBot(tenant: string, input: BotInput): Promise<Bot> {
    const res = await sdk.client.post<{ data: Bot }>(`${base(tenant)}/bots`, input);
    return res.data.data;
  },
  async updateBot(tenant: string, id: string, input: Omit<BotInput, "brain">): Promise<Bot> {
    const res = await sdk.client.put<{ data: Bot }>(`${base(tenant)}/bots/${id}`, input);
    return res.data.data;
  },
  async createInbox(tenant: string, input: InboxInput): Promise<void> {
    await sdk.client.post(`${base(tenant)}/inboxes`, input);
  },
  async updateInbox(tenant: string, id: string, input: InboxInput): Promise<void> {
    await sdk.client.put(`${base(tenant)}/inboxes/${id}`, input);
  },
  /** Moves a connected channel into the inbox. */
  async moveConnection(tenant: string, inbox: string, connection: string): Promise<void> {
    await sdk.client.put(`${base(tenant)}/inboxes/${inbox}/connections/${connection}`);
  },
};

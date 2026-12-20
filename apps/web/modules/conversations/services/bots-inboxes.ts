import { sdk } from "@/lib/sdk";
import type { AIAnswerReadiness } from "./reply-mode";

/** Bot kinds: a member (person), the AI runtime, the tenant's scripts, or a team of members. */
export type BotKind = "person" | "ai" | "script" | "team";

/** Bot brains the owner can create: an AI bot, a script bot or a team bot. */
export type BotBrain = "ai" | "script" | "team";

/** A bot of the tenant (agent conversation P7b): its agent's state applies to every inbox in inbox_ids. */
export interface Bot {
  id: string;
  name: string;
  brain: BotBrain;
  /** The team of a team bot. */
  team_id: string | null;
  /** How the bot produces replies (channel routing plan A1); a bot that is not a person has kind = brain. */
  kind: BotKind;
  is_default: boolean;
  agent_id: string;
  enabled: boolean;
  review_required: boolean;
  /** An AI bot's opt-ins to sending price answers / its own written answers itself (only without review). */
  auto_send_answers: boolean;
  auto_send_written_answers: boolean;
  /** Staff review of this bot's own AI answers against the bar an opt-in needs. */
  ai_answers: AIAnswerReadiness;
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

/** An agent of the tenant: a bot of one kind; a person agent is a member (member_id). */
export interface AgentRow {
  id: string;
  kind: BotKind;
  member_id: string | null;
  status: "active" | "disabled";
}

/** Anything an inbox can name as its bot: a bot (ai, script) or a member (person), by agent id. */
export interface Responder {
  agent_id: string;
  /** The member's user id (people only): what a team names its members by. */
  member_id?: string;
  name: string;
  kind: BotKind;
  enabled: boolean;
}

export interface Team {
  id: string;
  name: string;
  is_default: boolean;
  /** User ids of the members. */
  member_ids: string[];
  /** Agent ids of the members (the older form, kept by the API until the agent rows go). */
  agent_ids: string[];
}

export interface TeamInput {
  name: string;
  /** User ids of the members. */
  member_ids: string[];
}

export interface BotInput {
  name: string;
  brain: BotBrain;
  /** The team of a team bot (empty for other bots). */
  team_id: string;
  enabled: boolean;
  review_required: boolean;
  /** AI bot opt-ins (update only; omitted keeps them). */
  auto_send_answers?: boolean;
  auto_send_written_answers?: boolean;
}

export interface InboxInput {
  name: string;
  /** Agent id of the bot of any kind that takes new conversations; empty: straight to the fallback team. */
  first_agent_id: string;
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
  async agents(tenant: string, signal?: AbortSignal): Promise<AgentRow[]> {
    const res = await sdk.client.get<{ data: { items: AgentRow[] } }>(`${base(tenant)}/agents`, { signal });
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
  async createTeam(tenant: string, input: TeamInput): Promise<void> {
    await sdk.client.post(`${base(tenant)}/teams`, input);
  },
  async updateTeam(tenant: string, id: string, input: TeamInput): Promise<void> {
    await sdk.client.put(`${base(tenant)}/teams/${id}`, input);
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

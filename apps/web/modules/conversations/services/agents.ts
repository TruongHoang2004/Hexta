import { sdk } from "@/lib/sdk";

/**
 * Staff review of a bot's AI-written answers over the last `window_days` (sent or discarded, accepted unedited); kept
 * for display since the readiness bar was removed (owner decision 2026-12-06).
 */
export interface AIAnswerReadiness {
  ready: boolean;
  reviewed: number;
  accepted: number;
  accept_rate: number;
  min_reviewed: number;
  min_accept_rate: number;
  window_days: number;
  auto_sent_24h: number;
  daily_limit: number;
  min_confidence: number;
  min_route_probability: number;
}

/** Agent types: a bot agent (an AI bot), a team agent (one team), or a member's row (human). */
export type AgentType = "bot" | "team" | "human";

/**
 * An agent of the tenant (EPIC-013 R3). A routing agent (bot or team) is what a channel connection answers with;
 * connection_ids are the connections routed to it (a connection without its own agent counts for the default agent).
 */
export interface Agent {
  id: string;
  type: AgentType;
  kind: string;
  name: string;
  member_id: string | null;
  bot_id: string | null;
  /** A team agent's team, a bot agent's fallback team. */
  team_id: string;
  status: "active" | "disabled";
  review_policy: "none" | "required";
  session_inactivity_minutes: number;
  is_default: boolean;
  connection_ids: string[];
}

/** One AI bot of the tenant, with its bot agent's state. */
export interface Bot {
  id: string;
  name: string;
  brain: "ai";
  kind: string;
  is_default: boolean;
  agent_id: string;
  enabled: boolean;
  review_required: boolean;
  /** Opt-ins to sending price answers / its own written answers itself (only enabled without review). */
  auto_send_answers: boolean;
  auto_send_written_answers: boolean;
  ai_answers: AIAnswerReadiness;
}

/** A member a team can hold, by user id, with the name shown for them. */
export interface Person {
  member_id: string;
  name: string;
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

/** Creates (kind fixed at creation) or changes a routing agent; enabled and review apply to a bot agent. */
export interface AgentInput {
  kind?: "ai" | "team";
  name: string;
  team_id: string;
  enabled: boolean;
  review_required: boolean;
  session_inactivity_minutes: number;
  is_default: boolean;
}

/** A bot or team agent: what a channel connection can answer with. */
export const routingAgent = (agent: Agent) => agent.type === "bot" || agent.type === "team";

const base = (tenant: string) => `/api/v1/tenants/${tenant}`;

/** Agent, team and bot endpoints; every member reads, only the owner writes, and the API authorizes every call. */
export const agentsApi = {
  async agents(tenant: string, signal?: AbortSignal): Promise<Agent[]> {
    const res = await sdk.client.get<{ data: { items: Agent[] } }>(`${base(tenant)}/agents`, { signal });
    return res.data.data.items;
  },
  async bots(tenant: string, signal?: AbortSignal): Promise<Bot[]> {
    const res = await sdk.client.get<{ data: { items: Bot[] } }>(`${base(tenant)}/bots`, { signal });
    return res.data.data.items;
  },
  async teams(tenant: string, signal?: AbortSignal): Promise<Team[]> {
    const res = await sdk.client.get<{ data: { items: Team[] } }>(`${base(tenant)}/teams`, { signal });
    return res.data.data.items;
  },
  async createAgent(tenant: string, input: AgentInput): Promise<Agent> {
    const res = await sdk.client.post<{ data: Agent }>(`${base(tenant)}/agents`, input);
    return res.data.data;
  },
  async updateAgent(tenant: string, id: string, input: AgentInput): Promise<Agent> {
    const res = await sdk.client.put<{ data: Agent }>(`${base(tenant)}/agents/${id}`, input);
    return res.data.data;
  },
  /** Points a channel connection at a bot or team agent. */
  async setConnectionAgent(tenant: string, connection: string, agentID: string): Promise<Agent> {
    const res = await sdk.client.put<{ data: Agent }>(`${base(tenant)}/connections/${connection}/agent`, { agent_id: agentID });
    return res.data.data;
  },
  async createTeam(tenant: string, input: TeamInput): Promise<void> {
    await sdk.client.post(`${base(tenant)}/teams`, input);
  },
  async updateTeam(tenant: string, id: string, input: TeamInput): Promise<void> {
    await sdk.client.put(`${base(tenant)}/teams/${id}`, input);
  },
};

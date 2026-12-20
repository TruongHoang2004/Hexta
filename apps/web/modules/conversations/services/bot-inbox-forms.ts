import type { AgentRow, Bot, Responder } from "./bots-inboxes";

// Pure form rules for Settings › Bots & inboxes, matching the API limits (agent conversation P7b).

export const botInboxLimits = { name: 80, minHours: 1, maxHours: 168, defaultHours: 24 } as const;

export function validName(name: string): boolean {
  const trimmed = name.trim();
  return trimmed.length > 0 && [...trimmed].length <= botInboxLimits.name;
}

/** The inactivity window is edited in whole hours (1–168) and sent in minutes. */
export function validHours(hours: number): boolean {
  return Number.isInteger(hours) && hours >= botInboxLimits.minHours && hours <= botInboxLimits.maxHours;
}

export const hoursToMinutes = (hours: number) => hours * 60;

/** Minutes from the API shown as hours; a window that is not whole hours is rounded up. */
export const minutesToHours = (minutes: number) => Math.max(botInboxLimits.minHours, Math.ceil(minutes / 60));

/** The bot whose agent is the inbox's first agent, if any. */
export function inboxBot<B extends { agent_id: string }>(bots: B[], firstAgentID: string | null): B | undefined {
  return firstAgentID ? bots.find((bot) => bot.agent_id === firstAgentID) : undefined;
}

/** Bots and active members as the responders an inbox can name (bots first, then members by name). */
export function responders(
  bots: Bot[],
  agents: AgentRow[],
  members: { user_id: string; email?: string }[],
): Responder[] {
  const names = new Map(members.map((m) => [m.user_id, m.email || m.user_id]));
  const people = agents
    .filter((a) => a.kind === "person" && a.status === "active" && a.member_id && names.has(a.member_id))
    .map((a) => ({ agent_id: a.id, member_id: a.member_id ?? "", name: names.get(a.member_id ?? "") ?? "", kind: a.kind, enabled: true }))
    .sort((a, b) => a.name.localeCompare(b.name));
  return [...bots.map((b) => ({ agent_id: b.agent_id, name: b.name, kind: b.kind, enabled: b.enabled })), ...people];
}

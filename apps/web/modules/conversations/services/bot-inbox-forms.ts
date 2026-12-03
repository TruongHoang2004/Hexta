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

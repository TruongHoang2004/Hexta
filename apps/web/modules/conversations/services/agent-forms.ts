// Pure form rules for Settings › Agents and Teams, matching the API limits (EPIC-013 R3).

export const agentLimits = { name: 80, minHours: 1, maxHours: 168, defaultHours: 24 } as const;

export function validName(name: string): boolean {
  const trimmed = name.trim();
  return trimmed.length > 0 && [...trimmed].length <= agentLimits.name;
}

/** The inactivity window is edited in whole hours (1–168) and sent in minutes. */
export function validHours(hours: number): boolean {
  return Number.isInteger(hours) && hours >= agentLimits.minHours && hours <= agentLimits.maxHours;
}

export const hoursToMinutes = (hours: number) => hours * 60;

/** Minutes from the API shown as hours; a window that is not whole hours is rounded up. */
export const minutesToHours = (minutes: number) => Math.max(agentLimits.minHours, Math.ceil(minutes / 60));

/** Current members of the tenant by name: the people a team can hold. */
export function people(members: { user_id: string; email?: string }[]): { member_id: string; name: string }[] {
  return members
    .map((member) => ({ member_id: member.user_id, name: member.email || member.user_id }))
    .sort((a, b) => a.name.localeCompare(b.name));
}

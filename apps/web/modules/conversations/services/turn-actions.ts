// Agent actions (agent conversation migration P5): pure helpers that map the desk's turn commands onto the action
// endpoints (send, transfer, resolve) and recognize their turn version conflict. No React and no path aliases, so
// node --test can load this file directly.
import type { HandoffReason, ThreadCommand } from "../types";

/** Error code of a 409 whose `data` is the turn as it is now. */
export const turnVersionConflictCode = "TURN_VERSION_CONFLICT";

/** The tenant's agents as the desk needs them: each member's human agent, the bot agent and the default team. */
export interface AgentDirectory {
  /** member user id → human agent id */
  agentByMember: Record<string, string>;
  botAgentID: string;
  defaultTeamID: string;
}

export interface AgentRow {
  id: string;
  type: "human" | "bot";
  member_id: string | null;
  status: "active" | "disabled";
}
export interface TeamRow {
  id: string;
  is_default: boolean;
}

/** Builds the directory from GET /agents and GET /teams (bot agents are listed first; one bot per tenant). */
export function agentDirectory(agents: AgentRow[], teams: TeamRow[]): AgentDirectory {
  const agentByMember: Record<string, string> = {};
  for (const agent of agents) {
    if (agent.type === "human" && agent.member_id) agentByMember[agent.member_id] = agent.id;
  }
  return {
    agentByMember,
    botAgentID: agents.find((agent) => agent.type === "bot")?.id ?? "",
    defaultTeamID: teams.find((team) => team.is_default)?.id ?? "",
  };
}

export type TransferTarget = { to_agent_id: string } | { to_team_id: string; reason: HandoffReason };

const staffReasons: readonly string[] = [
  "customer_requested_staff",
  "insufficient_information",
  "ai_error",
  "business_review",
  "staff_handoff",
];

/**
 * The transfer a legacy desk command means: claim = the caller's own agent, assign = the member's agent (no member:
 * back to the team queue, keeping a staff reason the turn already has), handoff = the team queue with the reason,
 * return-to-bot = the bot agent. Null when the directory lacks the agent or team (the caller shows an error).
 */
export function transferTarget(args: {
  command: Exclude<ThreadCommand, "resolve">;
  directory: AgentDirectory;
  userID: string;
  assignee: string | null;
  reason: HandoffReason;
  currentReason?: string;
}): TransferTarget | null {
  const { command, directory, userID, assignee, reason, currentReason } = args;
  const agent = (member: string | null | undefined) => (member ? directory.agentByMember[member] : undefined);
  const team = (why: HandoffReason) => (directory.defaultTeamID ? { to_team_id: directory.defaultTeamID, reason: why } : null);
  switch (command) {
    case "claim": {
      const id = agent(userID);
      return id ? { to_agent_id: id } : null;
    }
    case "assign": {
      if (!assignee) {
        const keep = currentReason && staffReasons.includes(currentReason) ? (currentReason as HandoffReason) : "staff_handoff";
        return team(keep);
      }
      const id = agent(assignee);
      return id ? { to_agent_id: id } : null;
    }
    case "handoff":
      return team(reason);
    case "return-to-bot":
      return directory.botAgentID ? { to_agent_id: directory.botAgentID } : null;
  }
}

/** True for an agent action rejected because the turn changed since the client read it (409 TURN_VERSION_CONFLICT). */
export function isTurnVersionConflict(error: unknown): boolean {
  if (typeof error !== "object" || error === null) return false;
  const { status, code } = error as { status?: unknown; code?: unknown };
  return status === 409 && code === turnVersionConflictCode;
}

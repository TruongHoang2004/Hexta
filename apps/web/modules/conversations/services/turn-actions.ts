// Agent actions (agent conversation migration P5): pure helpers that map the desk's turn commands onto the action
// endpoints (send, transfer, resolve) and recognize their turn version conflict. No React and no path aliases, so
// node --test can load this file directly.
import type { HandoffReason, ThreadCommand } from "../types";

/** Error code of a 409 whose `data` is the turn as it is now. */
export const turnVersionConflictCode = "TURN_VERSION_CONFLICT";

/** The tenant's agents as the desk needs them: each member's human agent. */
export interface AgentDirectory {
  /** member user id → human agent id */
  agentByMember: Record<string, string>;
}

export interface AgentRow {
  id: string;
  type: "human" | "bot" | "team";
  member_id: string | null;
  status: "active" | "disabled";
}

/** Builds the directory from GET /agents. */
export function agentDirectory(agents: AgentRow[]): AgentDirectory {
  const agentByMember: Record<string, string> = {};
  for (const agent of agents) {
    if (agent.type === "human" && agent.member_id) agentByMember[agent.member_id] = agent.id;
  }
  return { agentByMember };
}

/**
 * The agent of one conversation as the API reports it (EPIC-013 R3: its connection's agent, else the default agent).
 * bot_agent_id is set while that agent is an enabled bot agent; team_id is the team a team transfer targets.
 */
export interface ConversationAgent {
  id: string;
  type: "bot" | "team" | "";
  team_id: string;
  is_default: boolean;
  bot_agent_id: string | null;
  review_required: boolean;
}

/** How the conversation's bot behaves, in the words of the former reply mode: off, suggest (review) or auto_send. */
export type BotMode = "off" | "suggest" | "auto_send";

export function botMode(agent: ConversationAgent | null | undefined): BotMode {
  if (!agent?.bot_agent_id) return "off";
  return agent.review_required ? "suggest" : "auto_send";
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
 * back to the conversation agent's team queue, keeping a staff reason the turn already has), handoff = that team
 * queue with the reason, return-to-bot = the conversation's bot agent. Null when the directory or the conversation
 * lacks the agent or team (the caller shows an error).
 */
export function transferTarget(args: {
  command: Exclude<ThreadCommand, "resolve">;
  directory: AgentDirectory;
  /** The conversation's agent: its bot agent takes return-to-bot, its team takes a team transfer. */
  conversation: ConversationAgent | null | undefined;
  userID: string;
  assignee: string | null;
  reason: HandoffReason;
  currentReason?: string;
}): TransferTarget | null {
  const { command, directory, conversation, userID, assignee, reason, currentReason } = args;
  const agent = (member: string | null | undefined) => (member ? directory.agentByMember[member] : undefined);
  const team = (why: HandoffReason) => (conversation?.team_id ? { to_team_id: conversation.team_id, reason: why } : null);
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
      return conversation?.bot_agent_id ? { to_agent_id: conversation.bot_agent_id } : null;
  }
}

/** True for an agent action rejected because the turn changed since the client read it (409 TURN_VERSION_CONFLICT). */
export function isTurnVersionConflict(error: unknown): boolean {
  if (typeof error !== "object" || error === null) return false;
  const { status, code } = error as { status?: unknown; code?: unknown };
  return status === 409 && code === turnVersionConflictCode;
}

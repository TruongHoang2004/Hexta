// Desk actions (EPIC-013 R4, design sections 4.2 and 4.6): pure rules for what the viewer may do with a conversation
// and its session, the request bodies of the actions and their version conflicts. No React and no path aliases, so
// node --test can load this file directly. UI gating only: the API authorizes every action.
import type { HandoffReason } from "../types";

/** Error code of a 409 whose `data` is the session (turn) as it is now. */
export const turnVersionConflictCode = "TURN_VERSION_CONFLICT";
/** Error code of a 409 whose `data` is the conversation as it is now. */
export const threadVersionConflictCode = "THREAD_VERSION_CONFLICT";

/** Who has the customer now: nothing in progress, the agent's bot, nobody (waiting for the team) or a team member. */
export type ThreadState = "idle" | "bot" | "waiting" | "member";

/**
 * The conversation's agent as the API reports it with the conversation. bot_agent_id is set while the agent is an
 * enabled bot agent (returning the conversation to the bot reaches it); team_id is the team whose members may take it.
 */
export interface ConversationAgent {
  id: string;
  kind: "bot" | "team";
  name: string;
  team_id: string;
  is_default: boolean;
  bot_agent_id: string | null;
  review_required: boolean;
}

/** How the conversation's bot behaves: off, suggest (staff review its replies) or auto_send. */
export type BotMode = "off" | "suggest" | "auto_send";

export function botMode(agent: ConversationAgent | null | undefined): BotMode {
  if (!agent?.bot_agent_id) return "off";
  return agent.review_required ? "suggest" : "auto_send";
}

/** The parts of a session (turn) these rules read. */
export interface SessionHandler {
  lifecycle: "open" | "closed";
  handler_kind: "bot" | "member";
  handler_member_id: string | null;
}

export interface Viewer {
  userID: string | undefined;
  owner: boolean;
  /** Member IDs of the conversation agent's team; null while unknown (the API then decides). */
  team: readonly string[] | null;
}

/** The viewer handles this open member session. */
export function handles(turn: SessionHandler | null | undefined, userID: string | undefined): boolean {
  return !!userID && turn?.lifecycle === "open" && turn.handler_kind === "member" && turn.handler_member_id === userID;
}

/** The viewer may act for the conversation agent's team: the owner, or a member of that team. */
export function actsForTeam(viewer: Viewer): boolean {
  return viewer.owner || (!!viewer.userID && (viewer.team === null || viewer.team.includes(viewer.userID)));
}

export interface DeskAccess {
  /** The viewer handles the open member session. */
  handling: boolean;
  /** Only the handling member sends (before any channel lock). */
  canReply: boolean;
  /** Take a waiting conversation (thread action claim). */
  canTake: boolean;
  /** Take a conversation over from the bot (thread action claim). */
  canTakeOver: boolean;
  /** Release a member's session to the team (session action transfer to team). */
  canRelease: boolean;
  /** Return the conversation to the agent's bot: transfer to bot from a member, return-to-bot from waiting. */
  canReturnToBot: boolean;
  /** Close the open session with an outcome. */
  canClose: boolean;
  /** Assign a member of the agent's team (owner only). */
  canAssign: boolean;
}

/** What the viewer may do with a conversation in its current state (design 4.2 transitions, 4.6 permissions). */
export function deskAccess(args: {
  state: ThreadState | undefined;
  turn: SessionHandler | null | undefined;
  agent: ConversationAgent | null | undefined;
  viewer: Viewer;
}): DeskAccess {
  const { state, turn, agent, viewer } = args;
  const open = turn?.lifecycle === "open";
  const handling = state === "member" && handles(turn, viewer.userID);
  const team = actsForTeam(viewer);
  const memberSession = state === "member" && open && (handling || viewer.owner);
  return {
    handling,
    canReply: handling,
    canTake: state === "waiting" && team,
    canTakeOver: state === "bot" && team,
    canRelease: memberSession,
    canReturnToBot: !!agent?.bot_agent_id && (memberSession || (state === "waiting" && viewer.owner)),
    canClose: open && (state === "member" || state === "bot") && (handling || viewer.owner),
    canAssign: viewer.owner && (state === "waiting" || state === "bot" || state === "member"),
  };
}

export interface ProposalAccess {
  /** The viewer may approve (send) the draft. */
  canSend: boolean;
  /** Approving the bot's own draft takes the conversation over for the viewer. */
  claimsOnSend: boolean;
  canDiscard: boolean;
  canRegenerate: boolean;
}

/**
 * What the viewer may do with the bot's draft, mirroring the draft actions: on a bot session a member of the agent's
 * team or the owner reviews it (approving takes the conversation over); on a member's session the handling member
 * (the owner may also reject). The bot cannot be asked while it is off.
 */
export function proposalAccess(turn: SessionHandler | null | undefined, viewer: Viewer, botOff = false): ProposalAccess {
  const open = turn?.lifecycle === "open";
  const botSession = open && turn?.handler_kind === "bot";
  const reviewer = botSession && actsForTeam(viewer);
  const mine = handles(turn, viewer.userID);
  return {
    canSend: reviewer || mine,
    claimsOnSend: botSession,
    canDiscard: reviewer || mine || (open && turn?.handler_kind === "member" && viewer.owner),
    canRegenerate: !botOff && (reviewer || mine),
  };
}

/** What the viewer may do with a session in the session list: close the open one, record a closed one's outcome. */
export function sessionAccess(turn: SessionHandler, userID: string | undefined, owner: boolean) {
  const open = turn.lifecycle === "open";
  const handler = !!userID && turn.handler_kind === "member" && turn.handler_member_id === userID;
  return { canClose: open && (owner || handler), canEditOutcome: !open && (owner || handler) };
}

/** Where a member's session goes: back to the agent's team with a reason, or back to the agent's bot. */
export type TransferTarget = { to: "team"; reason: HandoffReason } | { to: "bot" };

/** Body of the session action transfer at the session version the desk shows. */
export function transferBody(turn: { version: number }, target: TransferTarget) {
  return target.to === "team"
    ? { expected_turn_version: turn.version, to: "team" as const, reason: target.reason }
    : { expected_turn_version: turn.version, to: "bot" as const };
}

function conflictCode(error: unknown): string {
  if (typeof error !== "object" || error === null) return "";
  const { status, code } = error as { status?: unknown; code?: unknown };
  return status === 409 && typeof code === "string" ? code : "";
}

/** True for a session action rejected because the session changed since the client read it. */
export function isTurnVersionConflict(error: unknown): boolean {
  return conflictCode(error) === turnVersionConflictCode;
}

/** True for a thread action rejected because the conversation changed since the client read it. */
export function isThreadVersionConflict(error: unknown): boolean {
  return conflictCode(error) === threadVersionConflictCode;
}

/** Either version conflict: the desk refreshes the conversation instead of showing an error. */
export function isVersionConflict(error: unknown): boolean {
  return isTurnVersionConflict(error) || isThreadVersionConflict(error);
}

/** The tenant's agents and teams as the desk needs them: agent names on rows, team members for take and assign. */
export interface DeskDirectory {
  agents: Record<string, { id: string; name: string; kind: "bot" | "team"; team_id: string }>;
  teams: Record<string, { id: string; name: string; member_ids: string[] }>;
}

export function deskDirectory(
  agents: { id: string; name: string; kind: "bot" | "team"; team_id: string }[],
  teams: { id: string; name: string; member_ids: string[] }[],
): DeskDirectory {
  return {
    agents: Object.fromEntries(agents.map(({ id, name, kind, team_id }) => [id, { id, name, kind, team_id }])),
    teams: Object.fromEntries(teams.map(({ id, name, member_ids }) => [id, { id, name, member_ids }])),
  };
}

/** Member IDs of a team; null while the directory or the team is unknown. */
export function teamMembers(directory: DeskDirectory | null, teamID: string | undefined): readonly string[] | null {
  return (teamID && directory?.teams[teamID]?.member_ids) || null;
}

import { test } from "node:test";
import assert from "node:assert/strict";
import {
  botMode,
  deskAccess,
  deskDirectory,
  isThreadVersionConflict,
  isTurnVersionConflict,
  isVersionConflict,
  proposalAccess,
  sessionAccess,
  teamMembers,
  transferBody,
} from "./desk-actions.ts";

const botAgent = { id: "agent-bot", kind: "bot", name: "Shop bot", team_id: "team-sales", is_default: true, bot_agent_id: "agent-bot", review_required: true };
const teamAgent = { id: "agent-team", kind: "team", name: "Support", team_id: "team-support", is_default: false, bot_agent_id: null, review_required: true };
const team = ["sale", "other"];
const sale = { userID: "sale", owner: false, team };
const outsider = { userID: "stranger", owner: false, team };
const owner = { userID: "owner", owner: true, team };
const botTurn = { lifecycle: "open", handler_kind: "bot", handler_member_id: null, version: 3 };
const saleTurn = { lifecycle: "open", handler_kind: "member", handler_member_id: "sale", version: 5 };
const closedSaleTurn = { ...saleTurn, lifecycle: "closed" };

test("the bot mode follows the conversation's agent", () => {
  assert.equal(botMode(botAgent), "suggest");
  assert.equal(botMode({ ...botAgent, review_required: false }), "auto_send");
  assert.equal(botMode({ ...botAgent, bot_agent_id: null }), "off");
  assert.equal(botMode(teamAgent), "off");
  assert.equal(botMode(undefined), "off");
});

test("a waiting conversation is taken by a team member or the owner; only the owner returns it to the bot", () => {
  const waiting = (viewer, agent = botAgent) => deskAccess({ state: "waiting", turn: closedSaleTurn, agent, viewer });
  assert.equal(waiting(sale).canTake, true);
  assert.equal(waiting(owner).canTake, true);
  assert.equal(waiting(outsider).canTake, false);
  assert.equal(waiting(sale).canReturnToBot, false);
  assert.equal(waiting(owner).canReturnToBot, true);
  assert.equal(waiting(owner, teamAgent).canReturnToBot, false);
  assert.equal(waiting(owner).canAssign, true);
  assert.equal(waiting(sale).canAssign, false);
  // No session is open: nobody replies, closes or releases.
  for (const viewer of [sale, owner]) {
    const access = waiting(viewer);
    assert.equal(access.canReply || access.canClose || access.canRelease || access.canTakeOver, false);
  }
});

test("a bot conversation is taken over by a team member or the owner; only the owner closes it", () => {
  const bot = (viewer) => deskAccess({ state: "bot", turn: botTurn, agent: botAgent, viewer });
  assert.equal(bot(sale).canTakeOver, true);
  assert.equal(bot(outsider).canTakeOver, false);
  assert.equal(bot(sale).canClose, false);
  assert.equal(bot(owner).canClose, true);
  assert.equal(bot(sale).canReply, false);
  assert.equal(bot(owner).canReply, false);
  assert.equal(bot(owner).canRelease || bot(owner).canReturnToBot || bot(owner).canTake, false);
});

test("in a member's session only the handler replies; the handler or the owner releases, returns and closes", () => {
  const member = (viewer, agent = botAgent) => deskAccess({ state: "member", turn: saleTurn, agent, viewer });
  assert.deepEqual(member(sale), {
    handling: true,
    canReply: true,
    canTake: false,
    canTakeOver: false,
    canRelease: true,
    canReturnToBot: true,
    canClose: true,
    canAssign: false,
  });
  const ownerAccess = member(owner);
  assert.equal(ownerAccess.canReply, false);
  assert.equal(ownerAccess.canRelease && ownerAccess.canReturnToBot && ownerAccess.canClose && ownerAccess.canAssign, true);
  const colleague = member({ userID: "other", owner: false, team });
  assert.equal(colleague.canReply || colleague.canRelease || colleague.canClose || colleague.canTake, false);
  // A team agent has no bot to return to.
  assert.equal(member(sale, teamAgent).canReturnToBot, false);
});

test("an idle conversation has no action until the customer writes", () => {
  for (const viewer of [sale, owner]) {
    const access = deskAccess({ state: "idle", turn: closedSaleTurn, agent: botAgent, viewer });
    assert.equal(Object.values(access).some(Boolean), false);
  }
});

test("an unknown team leaves take to the API", () => {
  const access = deskAccess({ state: "waiting", turn: null, agent: botAgent, viewer: { userID: "anyone", owner: false, team: null } });
  assert.equal(access.canTake, true);
  assert.equal(deskAccess({ state: "waiting", turn: null, agent: botAgent, viewer: { userID: undefined, owner: false, team: null } }).canTake, false);
});

test("the bot's draft is reviewed by the team; a member's draft by its handler", () => {
  assert.deepEqual(proposalAccess(botTurn, sale), { canSend: true, claimsOnSend: true, canDiscard: true, canRegenerate: true });
  assert.deepEqual(proposalAccess(botTurn, outsider), { canSend: false, claimsOnSend: true, canDiscard: false, canRegenerate: false });
  assert.equal(proposalAccess(botTurn, owner, true).canRegenerate, false);
  assert.deepEqual(proposalAccess(saleTurn, sale), { canSend: true, claimsOnSend: false, canDiscard: true, canRegenerate: true });
  assert.deepEqual(proposalAccess(saleTurn, owner), { canSend: false, claimsOnSend: false, canDiscard: true, canRegenerate: false });
  assert.equal(proposalAccess(closedSaleTurn, sale).canSend, false);
});

test("sessions close by their member or the owner; closed ones take an outcome from the same people", () => {
  assert.deepEqual(sessionAccess(saleTurn, "sale", false), { canClose: true, canEditOutcome: false });
  assert.deepEqual(sessionAccess(saleTurn, "other", false), { canClose: false, canEditOutcome: false });
  assert.deepEqual(sessionAccess(botTurn, "sale", false), { canClose: false, canEditOutcome: false });
  assert.deepEqual(sessionAccess(botTurn, "owner", true), { canClose: true, canEditOutcome: false });
  assert.deepEqual(sessionAccess(closedSaleTurn, "sale", false), { canClose: false, canEditOutcome: true });
  assert.deepEqual(sessionAccess({ ...botTurn, lifecycle: "closed" }, "sale", false), { canClose: false, canEditOutcome: false });
});

test("a transfer names the target and, for the team, the reason", () => {
  assert.deepEqual(transferBody(saleTurn, { to: "team", reason: "ai_error" }), { expected_turn_version: 5, to: "team", reason: "ai_error" });
  assert.deepEqual(transferBody(saleTurn, { to: "bot" }), { expected_turn_version: 5, to: "bot" });
});

test("the directory names agents and lists team members", () => {
  const directory = deskDirectory(
    [{ id: "agent-bot", name: "Shop bot", kind: "bot", team_id: "team-sales", status: "active", connection_ids: [] }],
    [{ id: "team-sales", name: "Sales", member_ids: ["sale"], is_default: true }],
  );
  assert.deepEqual(directory.agents["agent-bot"], { id: "agent-bot", name: "Shop bot", kind: "bot", team_id: "team-sales" });
  assert.deepEqual(teamMembers(directory, "team-sales"), ["sale"]);
  assert.equal(teamMembers(directory, "team-gone"), null);
  assert.equal(teamMembers(null, "team-sales"), null);
});

test("version conflicts are recognized by status and code", () => {
  assert.equal(isTurnVersionConflict({ status: 409, code: "TURN_VERSION_CONFLICT" }), true);
  assert.equal(isThreadVersionConflict({ status: 409, code: "THREAD_VERSION_CONFLICT" }), true);
  assert.equal(isThreadVersionConflict({ status: 409, code: "TURN_VERSION_CONFLICT" }), false);
  assert.equal(isVersionConflict({ status: 409, code: "THREAD_VERSION_CONFLICT" }), true);
  assert.equal(isVersionConflict({ status: 409, code: "CONFLICT" }), false);
  assert.equal(isVersionConflict({ status: 400, code: "TURN_VERSION_CONFLICT" }), false);
  assert.equal(isVersionConflict(new Error("network")), false);
  assert.equal(isVersionConflict(null), false);
});

import { test } from "node:test";
import assert from "node:assert/strict";
import { agentDirectory, botMode, isTurnVersionConflict, transferTarget } from "./turn-actions.ts";

const directory = agentDirectory([
  { id: "bot-agent", type: "bot", member_id: null, status: "active" },
  { id: "team-agent", type: "team", member_id: null, status: "active" },
  { id: "agent-sale", type: "human", member_id: "sale", status: "active" },
  { id: "agent-owner", type: "human", member_id: "owner", status: "active" },
]);

// EPIC-013 R3: the conversation's own agent names the bot and the team (no longer the tenant's only bot and default team).
const conversation = { id: "bot-agent", type: "bot", team_id: "team-sales", is_default: true, bot_agent_id: "bot-agent", review_required: true };

test("the directory maps members to their human agents", () => {
  assert.deepEqual(directory, { agentByMember: { sale: "agent-sale", owner: "agent-owner" } });
});

test("the bot mode follows the conversation's agent", () => {
  assert.equal(botMode(conversation), "suggest");
  assert.equal(botMode({ ...conversation, review_required: false }), "auto_send");
  assert.equal(botMode({ ...conversation, bot_agent_id: null }), "off");
  assert.equal(botMode({ id: "team-agent", type: "team", team_id: "team-x", is_default: false, bot_agent_id: null, review_required: true }), "off");
  assert.equal(botMode(undefined), "off");
});

test("legacy desk commands map onto transfers", () => {
  const base = { directory, conversation, userID: "sale", assignee: null, reason: "staff_handoff" };
  assert.deepEqual(transferTarget({ ...base, command: "claim" }), { to_agent_id: "agent-sale" });
  assert.deepEqual(transferTarget({ ...base, command: "assign", assignee: "owner" }), { to_agent_id: "agent-owner" });
  assert.deepEqual(transferTarget({ ...base, command: "handoff", reason: "ai_error" }), {
    to_team_id: "team-sales",
    reason: "ai_error",
  });
  assert.deepEqual(transferTarget({ ...base, command: "return-to-bot" }), { to_agent_id: "bot-agent" });
  // Unassigning returns the turn to the queue and keeps a staff reason it already has.
  assert.deepEqual(transferTarget({ ...base, command: "assign", currentReason: "business_review" }), {
    to_team_id: "team-sales",
    reason: "business_review",
  });
  assert.deepEqual(transferTarget({ ...base, command: "assign", currentReason: "bot_off" }), {
    to_team_id: "team-sales",
    reason: "staff_handoff",
  });
});

test("a missing agent, team or bot yields no target", () => {
  const empty = agentDirectory([]);
  for (const command of ["claim", "handoff", "return-to-bot"]) {
    assert.equal(transferTarget({ command, directory: empty, conversation: undefined, userID: "sale", assignee: null, reason: "staff_handoff" }), null);
  }
  assert.equal(transferTarget({ command: "assign", directory, conversation, userID: "sale", assignee: "stranger", reason: "staff_handoff" }), null);
  // A team agent's conversation has no bot to return to; a team transfer goes to that agent's team.
  const team = { id: "team-agent", type: "team", team_id: "team-support", is_default: false, bot_agent_id: null, review_required: true };
  assert.equal(transferTarget({ command: "return-to-bot", directory, conversation: team, userID: "sale", assignee: null, reason: "staff_handoff" }), null);
  assert.deepEqual(transferTarget({ command: "handoff", directory, conversation: team, userID: "sale", assignee: null, reason: "ai_error" }), {
    to_team_id: "team-support",
    reason: "ai_error",
  });
});

test("only a 409 TURN_VERSION_CONFLICT is a turn version conflict", () => {
  // SDKApiError carries the HTTP status and the API error code.
  assert.equal(isTurnVersionConflict({ status: 409, code: "TURN_VERSION_CONFLICT" }), true);
  assert.equal(isTurnVersionConflict({ status: 409, code: "CONFLICT" }), false);
  assert.equal(isTurnVersionConflict({ status: 400, code: "TURN_VERSION_CONFLICT" }), false);
  assert.equal(isTurnVersionConflict(new Error("network")), false);
  assert.equal(isTurnVersionConflict(null), false);
});

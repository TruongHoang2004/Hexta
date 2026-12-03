import { test } from "node:test";
import assert from "node:assert/strict";
import { agentDirectory, isTurnVersionConflict, transferTarget } from "./turn-actions.ts";

const directory = agentDirectory(
  [
    { id: "bot-agent", type: "bot", member_id: null, status: "active" },
    { id: "agent-sale", type: "human", member_id: "sale", status: "active" },
    { id: "agent-owner", type: "human", member_id: "owner", status: "active" },
  ],
  [
    { id: "team-other", is_default: false },
    { id: "team-sales", is_default: true },
  ],
);

test("the directory maps members to their human agents and finds the bot and the default team", () => {
  assert.deepEqual(directory, {
    agentByMember: { sale: "agent-sale", owner: "agent-owner" },
    botAgentID: "bot-agent",
    defaultTeamID: "team-sales",
  });
});

test("legacy desk commands map onto transfers", () => {
  const base = { directory, userID: "sale", assignee: null, reason: "staff_handoff" };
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

test("a missing agent or team yields no target", () => {
  const empty = agentDirectory([], []);
  for (const command of ["claim", "handoff", "return-to-bot"]) {
    assert.equal(transferTarget({ command, directory: empty, userID: "sale", assignee: null, reason: "staff_handoff" }), null);
  }
  assert.equal(transferTarget({ command: "assign", directory, userID: "sale", assignee: "stranger", reason: "staff_handoff" }), null);
});

test("only a 409 TURN_VERSION_CONFLICT is a turn version conflict", () => {
  // SDKApiError carries the HTTP status and the API error code.
  assert.equal(isTurnVersionConflict({ status: 409, code: "TURN_VERSION_CONFLICT" }), true);
  assert.equal(isTurnVersionConflict({ status: 409, code: "CONFLICT" }), false);
  assert.equal(isTurnVersionConflict({ status: 400, code: "TURN_VERSION_CONFLICT" }), false);
  assert.equal(isTurnVersionConflict(new Error("network")), false);
  assert.equal(isTurnVersionConflict(null), false);
});

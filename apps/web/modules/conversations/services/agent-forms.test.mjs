import assert from "node:assert/strict";
import { test } from "node:test";
import { hoursToMinutes, minutesToHours, people, validHours, validName } from "./agent-forms.ts";

test("names are 1–80 characters after trimming", () => {
  assert.equal(validName("  Shop  "), true);
  assert.equal(validName("   "), false);
  assert.equal(validName("a".repeat(80)), true);
  assert.equal(validName("a".repeat(81)), false);
});

test("the inactivity window is whole hours within the API range", () => {
  assert.equal(validHours(1), true);
  assert.equal(validHours(168), true);
  assert.equal(validHours(0), false);
  assert.equal(validHours(169), false);
  assert.equal(validHours(1.5), false);
  assert.equal(hoursToMinutes(24), 1440);
  assert.equal(minutesToHours(1440), 24);
  assert.equal(minutesToHours(90), 2);
  assert.equal(minutesToHours(0), 1);
});

test("a team holds current members with an active human agent, by member id", () => {
  const agents = [
    { id: "a-bot", type: "bot", member_id: null, status: "active" },
    { id: "a-team", type: "team", member_id: null, status: "active" },
    { id: "a-sale", type: "human", member_id: "sale", status: "active" },
    { id: "a-gone", type: "human", member_id: "gone", status: "active" },
    { id: "a-off", type: "human", member_id: "off", status: "disabled" },
  ];
  assert.deepEqual(people(agents, [{ user_id: "sale", email: "sale@example.com" }, { user_id: "off" }]), [{ member_id: "sale", name: "sale@example.com" }]);
});

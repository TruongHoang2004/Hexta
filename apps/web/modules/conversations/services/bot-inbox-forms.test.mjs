import assert from "node:assert/strict";
import { test } from "node:test";
import { hoursToMinutes, inboxBot, minutesToHours, responders, validHours, validName } from "./bot-inbox-forms.ts";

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

test("an inbox's bot is found by its first agent", () => {
  const bots = [{ id: "b1", agent_id: "a1" }, { id: "b2", agent_id: "a2" }];
  assert.equal(inboxBot(bots, "a2")?.id, "b2");
  assert.equal(inboxBot(bots, null), undefined);
  assert.equal(inboxBot(bots, "missing"), undefined);
});

test("people carry their member id, the id a team names them by", () => {
  const bots = [{ id: "b1", agent_id: "a-bot", name: "Bot", kind: "ai", enabled: true }];
  const agents = [
    { id: "a-sale", kind: "person", member_id: "sale", status: "active" },
    { id: "a-gone", kind: "person", member_id: "gone", status: "active" },
    { id: "a-off", kind: "person", member_id: "off", status: "disabled" },
  ];
  const list = responders(bots, agents, [{ user_id: "sale", email: "sale@example.com" }, { user_id: "off" }]);
  assert.deepEqual(
    list.map((item) => [item.agent_id, item.member_id, item.name]),
    [["a-bot", undefined, "Bot"], ["a-sale", "sale", "sale@example.com"]],
  );
});

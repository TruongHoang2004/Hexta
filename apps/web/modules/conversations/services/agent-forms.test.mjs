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

test("a team holds current members of the tenant, by member id and name", () => {
  const members = [{ user_id: "zed", email: "zed@example.com" }, { user_id: "sale", email: "sale@example.com" }, { user_id: "plain" }];
  assert.deepEqual(people(members), [
    { member_id: "plain", name: "plain" },
    { member_id: "sale", name: "sale@example.com" },
    { member_id: "zed", name: "zed@example.com" },
  ]);
});

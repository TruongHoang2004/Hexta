import { test } from "node:test";
import assert from "node:assert/strict";
import { chartRows, customRangeProblem, durationParts, isQuiet, localDate, percentChange, share, statsRange } from "./utils.ts";

const preset = (period) => ({ period, from: "", to: "", connectionID: "", botID: "" });

test("statsRange covers whole local days ending today, half-open", () => {
  const now = new Date(2026, 11, 10, 15, 30);
  const today = statsRange(preset("today"), now);
  assert.equal(new Date(today.from).getTime(), new Date(2026, 11, 10).getTime());
  assert.equal(new Date(today.to).getTime(), new Date(2026, 11, 11).getTime());
  const week = statsRange(preset("7d"), now);
  assert.equal(new Date(week.from).getTime(), new Date(2026, 11, 4).getTime());
  assert.equal(new Date(week.to).getTime(), new Date(2026, 11, 11).getTime());
  const month = statsRange(preset("30d"), now);
  assert.equal(new Date(month.from).getTime(), new Date(2026, 10, 11).getTime());
});

test("a custom range includes both chosen days and is null while invalid", () => {
  const now = new Date(2026, 11, 10);
  const range = statsRange({ ...preset("custom"), from: "2026-12-01", to: "2026-12-03" }, now);
  assert.equal(new Date(range.from).getTime(), new Date(2026, 11, 1).getTime());
  assert.equal(new Date(range.to).getTime(), new Date(2026, 11, 4).getTime());
  assert.equal(statsRange({ ...preset("custom"), from: "", to: "2026-12-03" }, now), null);
  assert.equal(statsRange({ ...preset("custom"), from: "2026-12-05", to: "2026-12-03" }, now), null);
});

test("customRangeProblem names why a range cannot be read", () => {
  assert.equal(customRangeProblem("", ""), "missing");
  assert.equal(customRangeProblem("2026-02-30", "2026-03-01"), "missing");
  assert.equal(customRangeProblem("2026-12-05", "2026-12-01"), "reversed");
  assert.equal(customRangeProblem("2026-12-01", "2026-12-01"), null);
  // 93 days inclusive is allowed, 94 is not.
  assert.equal(customRangeProblem("2026-09-01", "2026-12-02"), null);
  assert.equal(customRangeProblem("2026-09-01", "2026-12-03"), "tooLong");
});

test("localDate formats the local calendar day", () => {
  assert.equal(localDate(new Date(2026, 0, 5, 23, 59)), "2026-01-05");
});

test("percentChange compares with the previous interval", () => {
  assert.equal(percentChange(150, 100), 50);
  assert.equal(percentChange(50, 100), -50);
  assert.equal(percentChange(0, 0), 0);
  assert.equal(percentChange(5, 0), null);
});

test("share is a one-decimal percentage and null without a whole", () => {
  assert.equal(share(1, 3), 33.3);
  assert.equal(share(0, 10), 0);
  assert.equal(share(1, 0), null);
});

test("durationParts picks the largest sensible unit", () => {
  assert.deepEqual(durationParts(0), { unit: "seconds", value: 0 });
  assert.deepEqual(durationParts(45_400), { unit: "seconds", value: 45 });
  assert.deepEqual(durationParts(150_000), { unit: "minutes", value: 3 });
  assert.deepEqual(durationParts(5_400_000), { unit: "hours", value: 1.5 });
});

const row = (bucket, extra = {}) => ({ bucket, ai_input_tokens: 0, ai_cached_input_tokens: 0, ...extra });

test("chartRows labels hours within a day and days across days, in the request's time zone", () => {
  const hours = chartRows([row("2026-12-09T17:00:00Z"), row("2026-12-09T18:00:00Z")], "hour", "Asia/Ho_Chi_Minh", "en-GB");
  assert.deepEqual(hours.map((r) => r.label), ["00:00", "01:00"]);
  const across = chartRows([row("2026-12-09T16:00:00Z"), row("2026-12-09T17:00:00Z")], "hour", "Asia/Ho_Chi_Minh", "en-GB");
  assert.deepEqual(across.map((r) => r.label), ["09/12 23:00", "10/12 00:00"]);
  const days = chartRows([row("2026-12-08T17:00:00Z"), row("2026-12-09T17:00:00Z")], "day", "Asia/Ho_Chi_Minh", "en-GB");
  assert.deepEqual(days.map((r) => r.label), ["09/12", "10/12"]);
});

test("chartRows derives uncached input tokens and never goes negative", () => {
  const [a, b] = chartRows([row("2026-12-09T17:00:00Z", { ai_input_tokens: 100, ai_cached_input_tokens: 40 }), row("2026-12-09T18:00:00Z", { ai_input_tokens: 10, ai_cached_input_tokens: 50 })], "hour", "UTC", "en-GB");
  assert.equal(a.uncached_input_tokens, 60);
  assert.equal(b.uncached_input_tokens, 0);
});

test("isQuiet is true only when both intervals are empty", () => {
  const empty = { inbound_messages: 0, outbound_messages: 0, new_conversations: 0, closed_conversations: 0, handoffs: 0, ai_sent: 0 };
  assert.equal(isQuiet(empty, empty), true);
  assert.equal(isQuiet({ ...empty, inbound_messages: 1 }, empty), false);
  assert.equal(isQuiet(empty, { ...empty, ai_sent: 1 }), false);
});

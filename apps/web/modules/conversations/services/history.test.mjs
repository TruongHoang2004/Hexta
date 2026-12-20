import { test } from "node:test";
import assert from "node:assert/strict";
import { historyEntries, inRange, openSession, resentReplies, sessionAt, withLatestSession } from "./history.ts";

const day = (at) => at.slice(0, 10);
const message = (seq, at = "2026-12-20T10:00:00Z", extra = {}) => ({
  id: `m${seq}`,
  thread_seq: seq,
  created_at: at,
  direction: "inbound",
  actor_id: "customer",
  body: `hello ${seq}`,
  delivery_status: "received",
  ...extra,
});
const session = (id, first, last, lifecycle = last === null ? "open" : "closed", opened = `2026-12-20T0${first}:00:00Z`) => ({
  turn: { id, lifecycle },
  first_seq: first,
  last_seq: last,
  opened_at: opened,
});
// A compact picture of the entries: d = day, s:<id> = session starts, c:<id> = latest closed, w / w* = waiting
// (current), <seq> = message.
const shape = (entries) =>
  entries.map((entry) => {
    switch (entry.kind) {
      case "day":
        return "d";
      case "session":
        return `s:${entry.session.turn.id}`;
      case "closed":
        return `c:${entry.session.turn.id}`;
      case "waiting":
        return entry.current ? "w*" : "w";
      default:
        return entry.message.thread_seq;
    }
  });
const build = (messages, sessions, options = {}) =>
  shape(historyEntries({ messages, sessions, complete: true, allMessages: true, waiting: false, dayKey: day, ...options }));

test("ranges hold their numbers; an open range has no end", () => {
  const closed = session("a", 3, 5);
  assert.equal(inRange(closed, 2), false);
  assert.equal(inRange(closed, 5), true);
  assert.equal(inRange(session("b", 6, null), 99), true);
  assert.equal(sessionAt([closed, session("b", 6, null)], 7).turn.id, "b");
  assert.equal(sessionAt([closed], 6), undefined);
  // An empty closed session holds nothing.
  assert.equal(inRange(session("e", 4, 3), 4), false);
});

test("a bot session handed over, the wait for staff and the member's session are told apart", () => {
  const messages = [1, 2, 3, 4, 5, 6].map((seq) => message(seq));
  const sessions = [session("bot", 1, 3), session("member", 5, null)];
  assert.deepEqual(build(messages, sessions), ["d", "s:bot", 1, 2, 3, "w", 4, "s:member", 5, 6]);
});

test("a closed latest session is marked, then the present wait", () => {
  const messages = [1, 2, 3].map((seq) => message(seq));
  assert.deepEqual(build(messages, [session("bot", 1, 2)], { waiting: true }), ["d", "s:bot", 1, 2, "c:bot", "w*", 3]);
  // Handed over after the bot's last message: no message since, the wait ends the history.
  assert.deepEqual(build(messages.slice(0, 2), [session("bot", 1, 2)], { waiting: true }), ["d", "s:bot", 1, 2, "c:bot", "w*"]);
  // Expired: the conversation is idle, nothing waits.
  assert.deepEqual(build(messages.slice(0, 2), [session("bot", 1, 2)]), ["d", "s:bot", 1, 2, "c:bot"]);
});

test("a team agent's conversation that never had a session is one waiting stretch", () => {
  assert.deepEqual(build([message(1), message(2)], [], { waiting: true }), ["d", "w*", 1, 2]);
});

test("an empty session is placed where it opened, also at the end", () => {
  const messages = [1, 2, 3].map((seq) => message(seq));
  // Taken from the wait and released without a reply, then the customer wrote again.
  const sessions = [session("bot", 1, 1), session("empty", 3, 2, "closed", "2026-12-20T05:00:00Z")];
  assert.deepEqual(build(messages, sessions, { waiting: true }), ["d", "s:bot", 1, "w", 2, "s:empty", "c:empty", "w*", 3]);
  // Just taken: the member's open session has no message yet.
  assert.deepEqual(build(messages, [session("bot", 1, 1), session("member", 4, null)]), ["d", "s:bot", 1, "w", 2, 3, "s:member"]);
});

test("sessions sharing a first number keep their opening order", () => {
  const sessions = [session("next", 2, null, "open", "2026-12-20T09:00:00Z"), session("empty", 2, 1, "closed", "2026-12-20T08:00:00Z")];
  assert.deepEqual(build([message(1), message(2)], [session("bot", 1, 1), ...sessions]), ["d", "s:bot", 1, "s:empty", "s:next", 2]);
});

test("nothing is claimed about stretches that are not loaded", () => {
  const messages = [5, 6, 7].map((seq) => message(seq));
  const sessions = [session("old", 1, 4), session("member", 6, null)];
  // Older messages are not loaded: the first message's stretch is known from the session list.
  assert.deepEqual(build(messages, sessions, { allMessages: false }), ["d", "w", 5, "s:member", 6, 7]);
  // Older sessions are not loaded either: message 5 may belong to one of them.
  assert.deepEqual(build(messages, [sessions[1]], { allMessages: false, complete: false }), ["d", 5, "s:member", 6, 7]);
  // While the session list loads there are no session dividers at all.
  assert.deepEqual(build(messages, [], { allMessages: false, complete: false }), ["d", 5, 6, 7]);
  // A session that started before the first loaded message gets no divider.
  assert.deepEqual(build([message(3), message(4)], [session("bot", 1, null)], { allMessages: false }), ["d", 3, 4]);
});

test("days divide messages before the session divider", () => {
  const messages = [message(1, "2026-12-19T10:00:00Z"), message(2, "2026-12-20T10:00:00Z")];
  assert.deepEqual(build(messages, [session("a", 1, 1), session("b", 2, null)]), ["d", "s:a", 1, "d", "s:b", 2]);
});

test("the open session is the latest turn's open range", () => {
  const sessions = [session("member", 5, null), session("bot", 1, 4)];
  assert.equal(openSession(sessions, "member").first_seq, 5);
  assert.equal(openSession(sessions, "bot"), undefined);
  assert.equal(openSession(sessions, undefined), undefined);
});

test("a failed reply counts as resent when a later identical reply in the same session did not fail", () => {
  const reply = (seq, status, extra = {}) =>
    message(seq, "2026-12-20T10:00:00Z", { direction: "outbound", actor_id: "sale", body: "Dạ", delivery_status: status, ...extra });
  const sessions = [session("one", 1, 3), session("two", 4, null)];
  assert.deepEqual([...resentReplies([reply(1, "failed"), reply(2, "sent")], sessions)], ["m1"]);
  // The same text in another session is a new reply, not a resend.
  assert.deepEqual([...resentReplies([reply(3, "failed"), reply(4, "sent")], sessions)], []);
  // Different files, or an earlier success, do not count.
  assert.deepEqual([...resentReplies([reply(1, "failed", { attachments: [{ media_id: "a" }] }), reply(2, "sent")], sessions)], []);
  assert.deepEqual([...resentReplies([reply(1, "sent"), reply(2, "failed")], sessions)], []);
});

test("the conversation's latest session joins a list that has not caught up with it", () => {
  const versioned = (id, first, last, version) => ({ ...session(id, first, last), turn: { ...session(id, first, last).turn, version } });
  const older = versioned("a", 1, 3, 4);
  const latest = versioned("b", 5, null, 1);
  assert.deepEqual(withLatestSession([older], null), [older]);
  // Not loaded yet (or the list is still loading): added as the newest.
  assert.deepEqual(withLatestSession([older], latest).map((s) => s.turn.id), ["b", "a"]);
  assert.deepEqual(withLatestSession([], latest), [latest]);
  // An older copy in the list is replaced by the conversation's; extra fields of the loaded copy stay.
  const stale = { ...versioned("b", 5, null, 1), orders: [{ id: "o1" }] };
  const closed = versioned("b", 5, 7, 2);
  const merged = withLatestSession([stale, older], closed);
  assert.equal(merged[0].last_seq, 7);
  assert.equal(merged[0].turn.lifecycle, "closed");
  assert.deepEqual(merged[0].orders, [{ id: "o1" }]);
  // A list copy at the same or a newer version wins.
  assert.equal(withLatestSession([closed], latest)[0].last_seq, 7);
  // With the latest session known, the history marks where it starts although the list was empty.
  assert.deepEqual(
    shape(historyEntries({ messages: [message(5), message(6)], sessions: withLatestSession([], latest), complete: false, allMessages: false, waiting: false, dayKey: day })),
    ["d", "s:b", 5, 6],
  );
});

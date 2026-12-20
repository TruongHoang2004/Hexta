// Conversation history by session range (EPIC-013 R4, design 4.4): messages belong to the conversation and are
// numbered by thread_seq; a session covers the range first_seq..last_seq (last_seq null while open). A message in no
// range arrived while the conversation waited for staff. No React and no path aliases, so node --test can load it.

export interface SeqMessage {
  id: string;
  thread_seq: number;
  created_at: string;
}

export interface SessionRange {
  turn: { id: string; lifecycle: "open" | "closed" };
  first_seq: number;
  last_seq: number | null;
  opened_at: string;
}

/** The session's range holds this message number. */
export function inRange(session: SessionRange, seq: number): boolean {
  return seq >= session.first_seq && (session.last_seq === null || seq <= session.last_seq);
}

/** The session whose range holds this message number, if it is loaded. */
export function sessionAt<S extends SessionRange>(sessions: readonly S[], seq: number): S | undefined {
  return sessions.find((session) => inRange(session, seq));
}

export type HistoryEntry<M, S> =
  | { kind: "day"; key: string; at: string }
  /** A session starts here (it may hold no message). */
  | { kind: "session"; key: string; session: S }
  /** The latest session closed here. */
  | { kind: "closed"; key: string; session: S }
  /** A stretch without a session starts here; `current` when it is the conversation's present wait for staff. */
  | { kind: "waiting"; key: string; current: boolean }
  | { kind: "message"; key: string; message: M };

/**
 * The history oldest first with its dividers: a day divider where a calendar day starts, a session divider where a
 * session's range starts (empty sessions included), a waiting divider where a stretch of messages outside any session
 * starts, and a closed divider after the latest session when it has closed. When the conversation waits for staff and
 * no message arrived since, a current waiting divider ends the history.
 *
 * Dividers are only placed where the loaded data says so: while older messages are not loaded, nothing is claimed
 * about the first loaded message's stretch unless the session list knows it; while older sessions are not loaded
 * (`complete` false), messages before the oldest loaded session get no session or waiting divider.
 */
export function historyEntries<M extends SeqMessage, S extends SessionRange>(args: {
  messages: readonly M[];
  sessions: readonly S[];
  /** Every session of the conversation is loaded. False while the session list is loading. */
  complete: boolean;
  /** Every message of the conversation is loaded (no older page). */
  allMessages: boolean;
  /** The conversation waits for staff now. */
  waiting: boolean;
  dayKey: (at: string) => string;
}): HistoryEntry<M, S>[] {
  const { complete, allMessages, waiting, dayKey } = args;
  const messages = [...args.messages].sort((a, b) => a.thread_seq - b.thread_seq);
  const ranges = [...args.sessions].sort((a, b) => a.first_seq - b.first_seq || a.opened_at.localeCompare(b.opened_at));
  // Session membership is known from this number on; earlier messages may belong to sessions not loaded yet.
  const knownFrom = complete ? 1 : ranges.length ? ranges[0].first_seq : Infinity;
  // Positions before the first loaded message are not on screen.
  const windowStart = allMessages || !messages.length ? 1 : messages[0].thread_seq;
  const latest = ranges.at(-1);
  const latestClosed = latest?.turn.lifecycle === "closed" ? latest : undefined;
  const latestEnd = latestClosed?.last_seq ?? null;

  const entries: HistoryEntry<M, S>[] = [];
  let next = 0;
  let closedDone = latestEnd === null || latestEnd + 1 < windowStart;
  let previous: string | null = null;
  let day = "";
  let inWaitingRun = false;
  let dividerBefore = false;

  // The latest session's close sits after its range, once its own divider (if any) is placed.
  const closeLatest = (position: number) => {
    if (closedDone || !latestClosed || latestEnd === null || position <= latestEnd) return;
    if (ranges.indexOf(latestClosed) >= next) return;
    entries.push({ kind: "closed", key: `closed-${latestClosed.turn.id}`, session: latestClosed });
    closedDone = true;
    inWaitingRun = false;
    dividerBefore = true;
  };
  const sessionStarts = (upTo: number) => {
    while (next < ranges.length && ranges[next].first_seq <= upTo) {
      const session = ranges[next++];
      if (session.first_seq < windowStart) continue;
      entries.push({ kind: "session", key: `session-${session.turn.id}`, session });
      inWaitingRun = false;
      dividerBefore = true;
      closeLatest(upTo);
    }
  };

  for (const message of messages) {
    const seq = message.thread_seq;
    dividerBefore = false;
    closeLatest(seq);
    const messageDay = dayKey(message.created_at);
    if (messageDay !== day) {
      entries.push({ kind: "day", key: `day-${messageDay}-${seq}`, at: message.created_at });
      day = messageDay;
    }
    sessionStarts(seq);
    const session = sessionAt(ranges, seq);
    const group = session ? session.turn.id : seq >= knownFrom ? "gap" : "unknown";
    if (group === "gap") {
      const starts =
        dividerBefore ||
        (previous !== null && previous !== "gap") ||
        (previous === null && (seq === 1 || allMessages || ranges.some((range) => inRange(range, seq - 1) || range.last_seq === seq - 1)));
      if (starts) {
        const later = ranges.some((range) => range.first_seq > seq);
        entries.push({ kind: "waiting", key: `waiting-${seq}`, current: waiting && !later });
        inWaitingRun = true;
      }
    } else {
      inWaitingRun = false;
    }
    entries.push({ kind: "message", key: message.id, message });
    previous = group;
  }
  sessionStarts(Infinity);
  closeLatest(Infinity);
  if (waiting && !inWaitingRun) entries.push({ kind: "waiting", key: "waiting-now", current: true });
  return entries;
}

/**
 * The loaded sessions (newest first) with the conversation's latest session in place. The conversation carries its
 * latest session with its range, so the history can mark where it starts before the session list has caught up: it
 * is added when the list does not have it yet, and replaces an older copy (lower version) of it.
 */
export function withLatestSession<S extends SessionRange & { turn: { version: number } }>(
  sessions: readonly S[],
  latest: S | null,
): S[] {
  if (!latest) return [...sessions];
  const index = sessions.findIndex((session) => session.turn.id === latest.turn.id);
  if (index < 0) return [latest, ...sessions];
  const loaded = sessions[index];
  if (loaded.turn.version >= latest.turn.version) return [...sessions];
  const result = [...sessions];
  result[index] = { ...loaded, turn: latest.turn, first_seq: latest.first_seq, last_seq: latest.last_seq };
  return result;
}

/** The open session of the latest turn, when the session list has it. */
export function openSession<S extends SessionRange>(sessions: readonly S[], turnID: string | undefined): S | undefined {
  return turnID ? sessions.find((session) => session.turn.id === turnID && session.turn.lifecycle === "open") : undefined;
}

interface ReplyMessage extends SeqMessage {
  direction: "inbound" | "outbound";
  actor_id: string;
  body: string;
  delivery_status: string;
  attachments?: { media_id: string }[];
}

/**
 * Failed replies that were already sent again: a later reply from the same person in the same session carries the
 * same text and files and did not fail. Read from the history, so it holds after a reload. Replies outside any loaded
 * session only match each other.
 */
export function resentReplies(messages: readonly ReplyMessage[], sessions: readonly SessionRange[]): Set<string> {
  const signature = (message: ReplyMessage) =>
    `${sessionAt(sessions, message.thread_seq)?.turn.id ?? ""}|${message.actor_id}|${message.body.trim()}|${(message.attachments ?? [])
      .map((attachment) => attachment.media_id)
      .join(",")}`;
  const latestOK = new Map<string, number>();
  for (const message of messages) {
    if (message.direction !== "outbound" || message.delivery_status === "failed") continue;
    const key = signature(message);
    if (message.thread_seq > (latestOK.get(key) ?? -Infinity)) latestOK.set(key, message.thread_seq);
  }
  const resent = new Set<string>();
  for (const message of messages) {
    if (message.delivery_status !== "failed") continue;
    const later = latestOK.get(signature(message));
    if (later !== undefined && later > message.thread_seq) resent.add(message.id);
  }
  return resent;
}

import { sdk } from "@/lib/sdk";
import type { CloseCause, SessionOutcome, WaitingReason } from "../types";
import { transferBody, type ConversationAgent, type ThreadState, type TransferTarget } from "./desk-actions";

/**
 * A session (stored as a turn): a stretch of the conversation handled by exactly one handler, the agent's bot or one
 * team member. It never changes handler and is never reopened (EPIC-013 R4).
 */
export interface MessagingTurn {
  id: string;
  thread_id: string;
  lifecycle: "open" | "closed";
  handler_kind: "bot" | "member";
  /** The member's user ID of a member session; null for the bot's. */
  handler_member_id: string | null;
  /** What the customer wants, as the bot's router read it (owner decision B1); absent until a bot run reported one. */
  customer_intent?: "purchase" | "after_sales" | "information";
  context_revision: number;
  /** Send it as expected_turn_version with the session actions. */
  version: number;
  /** When the session opened. */
  opened_at: string;
  /**
   * The session's range of message numbers (thread_seq); last_seq is null while the session is open, and an empty
   * closed session has last_seq = first_seq - 1.
   */
  first_seq: number;
  last_seq: number | null;
  last_activity_at: string;
  closed_at?: string;
  close_cause?: CloseCause;
  /** The member who closed the session (manual close, takeover, assignment, release, return to the bot). */
  closed_by?: string;
  /** Session outcome; a session not closed by a person has none until one is recorded. */
  outcome?: SessionOutcome;
  note?: string;
  /** Why the session was handed over (close cause handed_off or released). */
  handoff_reason?: WaitingReason;
  /** The bot's session has a proposal waiting for staff review; it does not expire until that is settled. */
  review_pending: boolean;
}
/** A conversation: one customer on one connection with one agent, which never changes. */
export interface MessagingThread {
  id: string;
  display_name: string;
  external_key: string;
  /** Bound channel connection of a real conversation; absent for simulator threads. */
  connection_id?: string;
  /** Presigned customer avatar (about 10 minutes); absent when the contact has none. */
  avatar_url?: string;
  agent_id: string;
  state: ThreadState;
  /** Advances on every state change; send it as expected_thread_version with the thread actions. */
  version: number;
  /** Set exactly while the conversation waits for staff. */
  waiting_since?: string;
  waiting_reason?: WaitingReason;
  /** Number of the conversation's last message. */
  last_seq: number;
  created_at: string;
  updated_at: string;
}
/** A conversation with its latest session (the open one, else the most recently closed); null if it never had one. */
export interface Conversation {
  thread: MessagingThread;
  turn: MessagingTurn | null;
  source: "simulator" | "facebook" | "telegram" | "testplatform";
}
export interface MessagingMessage {
  id: string;
  thread_id: string;
  /** The message's number in its conversation: dense from 1. The session whose range holds it covers it. */
  thread_seq: number;
  direction: "inbound" | "outbound";
  actor_id: string;
  body: string;
  // channel: a real provider reply whose progress is in delivery_status.
  status: "simulated" | "received" | "channel";
  created_at: string;
  content_type: "text" | "unsupported_media" | "media";
  /** Every attachment kind the customer sent (media and unsupported_media messages). */
  placeholder_meta: { media_kinds: string[] } | null;
  /** Stored attachments in send order; may be fewer than media_kinds. Older API builds omit the field. */
  attachments?: MessageAttachment[];
  delivery_status: "received" | "sending" | "sent" | "failed" | "unknown";
  delivery_error_reason: string;
}
export type AttachmentStatus = "pending" | "processing" | "ready" | "failed" | "deleted" | "unavailable";
/**
 * A stored customer attachment. URLs are short-lived presigned links, present only when ready:
 * image thumb_url (320px) and url (full); video url and optional poster_url; file url (served as a download).
 * unavailable: the media service could not be reached or does not know the object.
 */
export interface MessageAttachment {
  media_id: string;
  kind: "image" | "video" | "file";
  status: AttachmentStatus;
  content_type?: string;
  size_bytes?: number;
  width?: number;
  height?: number;
  duration_ms?: number;
  filename?: string;
  url?: string;
  thumb_url?: string;
  poster_url?: string;
  /** RFC3339 time the URLs stop working. */
  urls_expire_at?: string;
}
/** A knowledge record an AI-written answer relies on; label is empty when the source was removed. */
export interface ProposalCitation {
  source_id: string;
  kind: "product" | "document" | "script" | "fact";
  label?: string;
}
/** A bot reply proposal of a session. `stale` means that session has closed: it can never be sent. */
export interface ReplyProposal {
  id: string;
  turn_id: string;
  /** routing: the bot is still preparing it (no text yet); pending: waiting for a sale. */
  status: "routing" | "pending" | "sent" | "auto_sent" | "discarded" | "superseded" | "handed_off" | "no_candidate";
  route?: "script" | "answer" | "clarify" | "handoff";
  source?: "script" | "ai";
  script_version_id?: string;
  script_name?: string;
  script_version?: number;
  ai_run_id?: string;
  text?: string;
  reason?: string;
  stale: boolean;
  requested_by?: string;
  /** Knowledge sources of an AI-written answer (route answer, source ai), which waits for staff review unless AI answer auto-send sent it. */
  citations?: ProposalCitation[];
  /** The draft holding this proposal's text for review (agent conversation P6); approve or reject it with the draft actions. */
  draft_message_id?: string;
  created_at: string;
}
export interface MessagingDetail {
  conversation: Conversation;
  messages: MessagingMessage[];
  next_cursor: string;
  /** Live bot proposals of the latest session (at most one). */
  proposals?: ReplyProposal[];
  /** The conversation's own agent with its current settings. */
  agent: ConversationAgent;
}
/** One session of a conversation with its handler, its range of message numbers and orders created from Desk. */
export interface MessagingSession {
  turn: MessagingTurn;
  opened_at: string;
  /**
   * The session's range of message numbers (thread_seq); last_seq is null while the session is open, and an empty
   * closed session has last_seq = first_seq - 1.
   */
  first_seq: number;
  last_seq: number | null;
  message_count: number;
  /** Where the session starts in the thread; empty for a session without messages. */
  first_message_id: string;
  orders: { id: string; order_number: string; status: string }[];
}
export interface MessagingSessionPage {
  items: MessagingSession[];
  next_cursor: string;
}
export interface SessionInput {
  outcome: SessionOutcome;
  note: string;
}
export interface MessagingPage {
  items: Conversation[];
  next_cursor: string;
}
/**
 * all lists every conversation; the others list engaged ones only: waiting (for a member of the agent's team), review
 * (a bot answer waits for staff review), bot (the bot handles it), mine (the caller handles it).
 */
export type InboxFilter = "all" | "mine" | "waiting" | "bot" | "review";
/**
 * newest: newest first. priority: a bot answer waiting for review, then waiting for staff, mine, the bot's, other
 * members', the rest; newest first within each.
 */
export type InboxSort = "newest" | "priority";
/** Tenant-wide Desk notification state. */
export interface MessagingSummary {
  /** Conversations waiting for a member of their agent's team. */
  waiting_staff_count: number;
  /** Conversations the bot handles whose answer waits for staff review. */
  review_pending_count: number;
}
/** An approved draft: the reply that was sent and the conversation after it (after a takeover, the approver's session). */
export interface DraftApproval {
  message: MessagingMessage;
  conversation: Conversation;
}
export interface SendInput {
  expected_version: number;
  context_revision: number;
  body: string;
  request_key: string;
}
export interface ChannelSendInput {
  client_message_id: string;
  /** Required without attachments; max 2000 characters. */
  text?: string;
  /** Ready staff attachment media ids (max 10); each becomes its own message before the text. */
  attachments?: string[];
  expected_version: number;
  context_revision: number;
}
/** Session action send: a channel reply at the session version the desk shows. */
export interface ActionSendInput {
  client_message_id: string;
  text?: string;
  attachments?: string[];
  expected_turn_version: number;
}
/** Actor recorded on messages the bot sent itself (auto_send). */
export const botActorID = "system:bot";
const base = (tenant: string) => `/api/v1/tenants/${tenant}`;
export const messaging = {
  async list(
    tenant: string,
    query: { filter: InboxFilter; agentID: string; sort: InboxSort; cursor: string },
    signal?: AbortSignal,
  ): Promise<MessagingPage> {
    const { filter, agentID, sort, cursor } = query;
    const result = await sdk.client.get<{ data: MessagingPage }>(`${base(tenant)}/conversations`, {
      params: { filter, cursor, limit: 20, sort, ...(agentID ? { agent_id: agentID } : {}) },
      signal,
    });
    return result.data.data;
  },
  async summary(tenant: string, signal?: AbortSignal): Promise<MessagingSummary> {
    const result = await sdk.client.get<{ data: MessagingSummary }>(`${base(tenant)}/conversations/summary`, { signal });
    return result.data.data;
  },
  async detail(tenant: string, thread: string, cursor = "", signal?: AbortSignal): Promise<MessagingDetail> {
    const result = await sdk.client.get<{ data: MessagingDetail }>(`${base(tenant)}/conversations/${thread}/messages`, {
      params: { cursor, limit: 50 },
      signal,
    });
    return result.data.data;
  },
  /** Sessions of a conversation, newest first. */
  async sessions(tenant: string, thread: string, cursor = "", signal?: AbortSignal): Promise<MessagingSessionPage> {
    const result = await sdk.client.get<{ data: MessagingSessionPage }>(
      `${base(tenant)}/conversations/${thread}/sessions`,
      { params: { cursor, limit: 20 }, signal },
    );
    return result.data.data;
  },
  /** Closes the open session now with an outcome (its handling member, or the owner). */
  async closeSession(tenant: string, turn: MessagingTurn, input: SessionInput): Promise<MessagingTurn> {
    const result = await sdk.client.post<{ data: MessagingTurn }>(`${base(tenant)}/turns/${turn.id}/close`, {
      expected_version: turn.version,
      ...input,
    });
    return result.data.data;
  },
  /** Records or edits a closed session's outcome and note (owner or the member who handled it). */
  async updateOutcome(tenant: string, turn: MessagingTurn, input: SessionInput): Promise<MessagingTurn> {
    const result = await sdk.client.post<{ data: MessagingTurn }>(`${base(tenant)}/turns/${turn.id}/outcome`, {
      expected_version: turn.version,
      ...input,
    });
    return result.data.data;
  },
  /**
   * Thread action claim: takes a waiting conversation, or takes it over from the bot, at the conversation version the
   * desk shows. A stale version fails with 409 THREAD_VERSION_CONFLICT.
   */
  async claim(tenant: string, thread: MessagingThread): Promise<Conversation> {
    const result = await sdk.client.post<{ data: Conversation }>(`${base(tenant)}/conversations/${thread.id}/actions/claim`, {
      expected_thread_version: thread.version,
    });
    return result.data.data;
  },
  /** Thread action assign (owner): gives the conversation to a member of its agent's team. */
  async assign(tenant: string, thread: MessagingThread, memberID: string): Promise<Conversation> {
    const result = await sdk.client.post<{ data: Conversation }>(`${base(tenant)}/conversations/${thread.id}/actions/assign`, {
      expected_thread_version: thread.version,
      member_id: memberID,
    });
    return result.data.data;
  },
  /** Thread action return-to-bot: a waiting conversation (owner) or a member's goes back to the agent's bot. */
  async returnToBot(tenant: string, thread: MessagingThread): Promise<Conversation> {
    const result = await sdk.client.post<{ data: Conversation }>(
      `${base(tenant)}/conversations/${thread.id}/actions/return-to-bot`,
      { expected_thread_version: thread.version },
    );
    return result.data.data;
  },
  /**
   * Session action transfer: the member's session closes and the conversation goes to the agent's team (with a reason)
   * or back to its bot. A stale session version fails with 409 TURN_VERSION_CONFLICT.
   */
  async transfer(tenant: string, turn: MessagingTurn, target: TransferTarget): Promise<Conversation> {
    const result = await sdk.client.post<{ data: Conversation }>(
      `${base(tenant)}/turns/${turn.id}/actions/transfer`,
      transferBody(turn, target),
    );
    return result.data.data;
  },
  /**
   * Draft action approve: sends a pending draft as-is (no text) or edited at the session version the reviewer saw.
   * Approving the bot's own draft takes the conversation over. Retry with the same client_message_id to replay. A stale
   * version fails with 409 TURN_VERSION_CONFLICT.
   */
  async approveDraft(
    tenant: string,
    draft: string,
    input: { expected_turn_version: number; client_message_id: string; text?: string },
  ): Promise<DraftApproval> {
    const result = await sdk.client.post<{ data: DraftApproval }>(`${base(tenant)}/drafts/${draft}/approve`, input);
    return result.data.data;
  },
  /** Draft action reject: nothing is sent. */
  async rejectDraft(tenant: string, draft: string, turn: MessagingTurn): Promise<MessagingTurn> {
    const result = await sdk.client.post<{ data: MessagingTurn }>(`${base(tenant)}/drafts/${draft}/reject`, {
      expected_turn_version: turn.version,
    });
    return result.data.data;
  },
  /** Session action ask-bot: a new bot draft for the conversation's newest customer message; returns the routing job. */
  async askBot(tenant: string, turn: MessagingTurn): Promise<ReplyProposal> {
    const result = await sdk.client.post<{ data: ReplyProposal }>(`${base(tenant)}/turns/${turn.id}/actions/ask-bot`, {
      expected_turn_version: turn.version,
    });
    return result.data.data;
  },
  /** Session action send; retry with the same client_message_id to replay instead of duplicating. */
  async sendAction(tenant: string, turn: string, input: ActionSendInput): Promise<MessagingMessage> {
    const result = await sdk.client.post<{ data: MessagingMessage }>(`${base(tenant)}/turns/${turn}/actions/send`, input);
    return result.data.data;
  },
  /** A simulated reply of the handling member in a simulator conversation. */
  async send(tenant: string, turn: string, input: SendInput): Promise<MessagingMessage> {
    const result = await sdk.client.post<{ data: MessagingMessage }>(`${base(tenant)}/turns/${turn}/send-simulation`, input);
    return result.data.data;
  },
};

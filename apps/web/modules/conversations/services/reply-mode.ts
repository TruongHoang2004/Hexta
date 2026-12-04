import { sdk } from "@/lib/sdk";

/** off is every tenant's default: the bot never runs and new conversations wait for staff. */
export type ReplyMode = "off" | "suggest" | "auto_send";

/**
 * Staff review of AI-written answers over the last `window_days`, against the bar the owner must meet before the bot
 * may send AI answers itself: `reviewed` (sent or discarded) and `accepted` (sent unedited).
 */
export interface AIAnswerReadiness {
  ready: boolean;
  reviewed: number;
  accepted: number;
  accept_rate: number;
  min_reviewed: number;
  min_accept_rate: number;
  window_days: number;
  auto_sent_24h: number;
  daily_limit: number;
  min_confidence: number;
  min_route_probability: number;
}

/** The tenant's bot reply mode. `configured` is false until the owner first saves one; the mode then reads as off. */
export interface ReplySettings {
  reply_mode: ReplyMode;
  configured: boolean;
  /** auto_send only: the bot also sends templated AI price answers itself (owner opt-in). */
  auto_send_answers: boolean;
  /** auto_send only: the bot also sends its own written answers (grounded, cited, confident) itself (owner opt-in). */
  auto_send_written_answers: boolean;
  ai_answers: AIAnswerReadiness;
  version: number;
  updated_at?: string;
}

/** The two automatic AI answer opt-ins: the price template and the bot's own written answers. */
export type AutoAnswerKind = "answers" | "written";

export interface AutoSendOptIns {
  auto_send_answers?: boolean;
  auto_send_written_answers?: boolean;
}

const base = (tenant: string) => `/api/v1/tenants/${tenant}/settings/reply-mode`;

/** Reply mode endpoints; the API allows every member to read and only the owner to change. */
export const replyMode = {
  async get(tenant: string, signal?: AbortSignal): Promise<ReplySettings> {
    const res = await sdk.client.get<{ data: ReplySettings }>(base(tenant), { signal });
    return res.data.data;
  },
  /** expected_version is the version last read; a stale version is rejected with 409. Omitted opt-ins are kept. */
  async update(tenant: string, mode: ReplyMode, expectedVersion: number, optIns: AutoSendOptIns = {}): Promise<ReplySettings> {
    const res = await sdk.client.put<{ data: ReplySettings }>(base(tenant), {
      reply_mode: mode,
      expected_version: expectedVersion,
      ...optIns,
    });
    return res.data.data;
  },
};

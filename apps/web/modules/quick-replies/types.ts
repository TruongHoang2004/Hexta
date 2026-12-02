/** Mirrors the Go API quick reply DTOs (services/api/internal/present/http/dto). */

/** A canned reply staff insert into the reply box and edit before sending. */
export interface QuickReply {
  id: string;
  title: string;
  body: string;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface QuickReplyInput {
  title: string;
  body: string;
}

/** API limits; the server trims and enforces them again. */
export const quickReplyLimits = { title: 80, body: 2000, count: 200 } as const;

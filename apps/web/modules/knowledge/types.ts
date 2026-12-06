/** Mirrors the Go API knowledge document DTOs (services/api/internal/present/http/dto). */

/**
 * AI knowledge sync status: pending = waiting to be indexed for the bot, done = indexed, failed = rejected
 * (sync_error holds a code). Empty when the API has no sync record yet.
 */
export type KnowledgeSyncState = "pending" | "done" | "failed" | "";

/** A business document (FAQ, policy) the bot may answer from. */
export interface KnowledgeDocument {
  id: string;
  title: string;
  body: string;
  /** Limits the document to bots whose playbook names one of these tags; untagged documents serve every bot. */
  tags: string[];
  version: number;
  sync_state: KnowledgeSyncState;
  sync_error?: string;
  created_by: string;
  updated_by: string;
  created_at: string;
  updated_at: string;
}

export interface KnowledgeDocumentPage {
  items: KnowledgeDocument[];
  total: number;
  page: number;
  size: number;
  /** The caller is the tenant owner and may create, edit and delete documents. */
  can_manage: boolean;
}

export interface KnowledgeDocumentInput {
  title: string;
  body: string;
  tags: string[];
}

/** API limits; the server trims and enforces them again. */
export const knowledgeLimits = { title: 200, body: 20000, tags: 10, tag: 100 } as const;

/** Trims tags and drops empty ones and later duplicates (case and spacing ignored), as the API stores them. */
export function cleanKnowledgeTags(tags: string[]): string[] {
  const seen = new Set<string>();
  const result: string[] = [];
  for (const tag of tags) {
    const value = tag.trim().split(/\s+/).join(" ");
    const key = value.toLowerCase();
    if (!key || seen.has(key)) continue;
    seen.add(key);
    result.push(value);
  }
  return result;
}

/** How staff decided an AI answer: sent unedited, edited then sent, or discarded. */
export type ReviewOutcome = "sent" | "edited" | "discarded";
/** 0 low, 1 normal, 2 high: higher examples are shown to the answer model first. */
export type ReviewPriority = 0 | 1 | 2;
export type ReviewSort = "newest" | "priority";

/** A staff review of an AI answer the bot learns from (owner decision 2026-12-04). Texts are masked of customer data. */
export interface ReviewExample {
  id: string;
  outcome: ReviewOutcome;
  question: string;
  ai_text: string;
  final_text?: string;
  priority: ReviewPriority;
  reviewed_by: string;
  revision: number;
  sync_state: KnowledgeSyncState;
  sync_error?: string;
  created_at: string;
  updated_at: string;
}

export interface ReviewExamplePage {
  items: ReviewExample[];
  total: number;
  page: number;
  size: number;
  /** The caller is the tenant owner and may change priority or delete examples. */
  can_manage: boolean;
}

import { sdk } from "@/lib/sdk";
import type { ReviewExample, ReviewExamplePage, ReviewOutcome, ReviewPriority, ReviewSort } from "../types";

const base = (tenant: string) => `/api/v1/tenants/${tenant}/review-examples`;

/** Review example endpoints; every member reads, only the owner changes, and the API authorizes every call. */
export const reviewExamples = {
  async list(
    tenant: string,
    query: { page: number; outcome: ReviewOutcome | ""; sort: ReviewSort },
    signal?: AbortSignal,
  ): Promise<ReviewExamplePage> {
    const res = await sdk.client.get<{ data: ReviewExamplePage }>(base(tenant), {
      params: { page: query.page, size: 20, sort: query.sort, ...(query.outcome ? { outcome: query.outcome } : {}) },
      signal,
    });
    return res.data.data;
  },
  /** expected_revision is the revision last read; a stale revision is rejected with 409. */
  async setPriority(tenant: string, example: ReviewExample, priority: ReviewPriority): Promise<ReviewExample> {
    const res = await sdk.client.patch<{ data: ReviewExample }>(`${base(tenant)}/${example.id}`, {
      priority,
      expected_revision: example.revision,
    });
    return res.data.data;
  },
  async remove(tenant: string, example: ReviewExample): Promise<void> {
    await sdk.client.delete(`${base(tenant)}/${example.id}`, { params: { expected_revision: example.revision } });
  },
};

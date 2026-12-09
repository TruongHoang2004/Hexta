import { sdk } from "@/lib/sdk";
import type { BulkRequest, ChannelAccess, NewPost, PlannedTime, Post, PostEdit, PostStatus } from "../types";

const base = (tenant: string) => `/api/v1/tenants/${tenant}/publishing`;

export interface PostQuery {
  status?: PostStatus;
  from?: string;
  to?: string;
}

const target = (tenant: string, post: Post, action: string) => `${base(tenant)}/posts/${post.id}/${action}`;

/** Post endpoints; the API authorizes every call and rejects a stale version with 409. */
export const publishingPosts = {
  /** Empty while publishing is off or the person has no channel. */
  async access(tenant: string, signal?: AbortSignal): Promise<ChannelAccess[]> {
    const res = await sdk.client.get<{ data: { items: ChannelAccess[] } }>(`${base(tenant)}/access`, { signal });
    return res.data.data.items;
  },
  async list(tenant: string, query: PostQuery, signal?: AbortSignal): Promise<Post[]> {
    const res = await sdk.client.get<{ data: { items: Post[] } }>(`${base(tenant)}/posts`, { params: query, signal });
    return res.data.data.items;
  },
  async create(tenant: string, input: NewPost): Promise<Post[]> {
    const res = await sdk.client.post<{ data: { items: Post[] } }>(`${base(tenant)}/posts`, input);
    return res.data.data.items;
  },
  async previewBulk(tenant: string, input: BulkRequest): Promise<PlannedTime[]> {
    const res = await sdk.client.post<{ data: { items: PlannedTime[] } }>(`${base(tenant)}/posts/bulk/preview`, input);
    return res.data.data.items;
  },
  /** All posts or none. */
  async createBulk(tenant: string, input: BulkRequest): Promise<number> {
    const res = await sdk.client.post<{ data: { items: Post[] } }>(`${base(tenant)}/posts/bulk`, input);
    return res.data.data.items.length;
  },
  /** A suggestion only: nothing is saved. */
  async caption(tenant: string, input: { brief: string; draft: string; language: string }, signal?: AbortSignal): Promise<{ text: string; simulated: boolean }> {
    const res = await sdk.client.post<{ data: { text: string; simulated: boolean } }>(`${base(tenant)}/captions`, input, { signal });
    return res.data.data;
  },
  async edit(tenant: string, post: Post, input: PostEdit): Promise<void> {
    await sdk.client.put(`${base(tenant)}/posts/${post.id}`, { ...input, expected_version: post.version });
  },
  async act(tenant: string, post: Post, action: "publish" | "submit" | "cancel"): Promise<void> {
    await sdk.client.post(target(tenant, post, action), { expected_version: post.version });
  },
  /** All or nothing: one stale or forbidden post rejects the whole request. */
  async review(tenant: string, posts: Pick<Post, "id" | "version">[], decision: "approve" | "reject", note = ""): Promise<void> {
    await sdk.client.post(`${base(tenant)}/posts/review`, {
      items: posts.map((post) => ({ id: post.id, expected_version: post.version })),
      decision,
      note,
    });
  },
  async resolve(tenant: string, post: Post, published: boolean): Promise<void> {
    await sdk.client.post(target(tenant, post, "resolve"), {
      expected_version: post.version,
      outcome: published ? "published" : "not_published",
    });
  },
};

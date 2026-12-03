import { sdk } from "@/lib/sdk";

/**
 * The owner's free-text guidance for how the AI words the replies it drafts (tone, how to address customers,
 * greetings and closings). `version` is 0 and `updated_at` null until the owner first saves.
 */
export interface AIInstructions {
  instructions: string;
  version: number;
  updated_at: string | null;
}

const base = (tenant: string) => `/api/v1/tenants/${tenant}/settings/ai-instructions`;

/** AI instructions endpoints; the API allows every member to read and only the owner to change. */
export const aiInstructions = {
  async get(tenant: string, signal?: AbortSignal): Promise<AIInstructions> {
    const res = await sdk.client.get<{ data: AIInstructions }>(base(tenant), { signal });
    return res.data.data;
  },
  /** expected_version is the version last read (0 before the first save); a stale version is rejected with 409. */
  async update(tenant: string, instructions: string, expectedVersion: number): Promise<AIInstructions> {
    const res = await sdk.client.put<{ data: AIInstructions }>(base(tenant), {
      instructions,
      expected_version: expectedVersion,
    });
    return res.data.data;
  },
};

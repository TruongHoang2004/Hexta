import { sdk } from "@/lib/sdk";

/** Persona enums; "" means not set (the AI keeps its default). */
export const playbookTones = ["friendly", "professional", "casual", "enthusiastic"] as const;
export const playbookLengths = ["short", "medium", "detailed"] as const;
export const playbookEmojis = ["none", "light", "free"] as const;
export const playbookLanguages = ["auto", "vi", "en"] as const;

/** Limits the API enforces (characters after trimming). */
export const playbookLimits = {
  pronoun: 30,
  phrase: 300,
  listItems: 10,
  listItem: 200,
  instructions: 4000,
  examples: 8,
  exampleCustomer: 300,
  exampleReply: 600,
} as const;

export interface PlaybookExample {
  customer: string;
  reply: string;
}

/** How an AI bot words its replies (tenant bot customization P1). It never changes facts, prices or policies. */
export interface PlaybookPersona {
  self_pronoun: string;
  customer_pronoun: string;
  tone: string;
  length: string;
  emoji: string;
  language: string;
  greeting: string;
  closing: string;
  do: string[];
  dont: string[];
  instructions: string;
  examples: PlaybookExample[];
}

export interface PlaybookContent {
  schema_version: 1;
  persona: PlaybookPersona;
}

export interface PlaybookVersion {
  id: string;
  number: number;
  content: PlaybookContent;
  content_hash: string;
  updated_at: string;
  /** null for the draft. */
  published_at: string | null;
}

/** A bot's playbook: `active` is what the bot answers with (null: the workspace AI instructions apply). */
export interface BotPlaybook {
  bot_id: string;
  version: number;
  active: PlaybookVersion | null;
  draft: PlaybookVersion | null;
  /** How the draft (else the published version) reaches the AI. */
  draft_preview: string;
  updated_at: string | null;
}

export interface PlaybookPreset {
  id: string;
  name: string;
  description: string;
  content: PlaybookContent;
}

export function emptyPlaybook(): PlaybookContent {
  return {
    schema_version: 1,
    persona: {
      self_pronoun: "",
      customer_pronoun: "",
      tone: "",
      length: "",
      emoji: "",
      language: "",
      greeting: "",
      closing: "",
      do: [],
      dont: [],
      instructions: "",
      examples: [],
    },
  };
}

const base = (tenant: string, bot: string) => `/api/v1/tenants/${tenant}/bots/${bot}/playbook`;

/** Bot playbook endpoints; every member reads, only the owner changes, and the API authorizes every call. */
export const botPlaybooks = {
  async get(tenant: string, bot: string, signal?: AbortSignal): Promise<BotPlaybook> {
    const res = await sdk.client.get<{ data: BotPlaybook }>(base(tenant, bot), { signal });
    return res.data.data;
  },
  async presets(tenant: string, signal?: AbortSignal): Promise<PlaybookPreset[]> {
    const res = await sdk.client.get<{ data: PlaybookPreset[] }>(`/api/v1/tenants/${tenant}/bot-playbook-presets`, { signal });
    return res.data.data;
  },
  /** expected_version is the playbook version last read; a stale version is rejected with 409. */
  async saveDraft(tenant: string, bot: string, content: PlaybookContent, expectedVersion: number): Promise<BotPlaybook> {
    const res = await sdk.client.put<{ data: BotPlaybook }>(`${base(tenant, bot)}/draft`, {
      content,
      expected_version: expectedVersion,
    });
    return res.data.data;
  },
  async publish(tenant: string, bot: string, expectedVersion: number): Promise<BotPlaybook> {
    const res = await sdk.client.post<{ data: BotPlaybook }>(`${base(tenant, bot)}/publish`, { expected_version: expectedVersion });
    return res.data.data;
  },
  /** Copies a published version into the draft; it still has to be published. */
  async restore(tenant: string, bot: string, versionID: string, expectedVersion: number): Promise<BotPlaybook> {
    const res = await sdk.client.post<{ data: BotPlaybook }>(`${base(tenant, bot)}/versions/${versionID}/restore`, {
      expected_version: expectedVersion,
    });
    return res.data.data;
  },
};

/** Trims texts and drops empty list items and examples, as the API stores them. */
export function normalizePlaybook(content: PlaybookContent): PlaybookContent {
  const p = content.persona;
  const list = (values: string[]) => values.map((value) => value.trim()).filter(Boolean);
  return {
    schema_version: 1,
    persona: {
      self_pronoun: p.self_pronoun.trim(),
      customer_pronoun: p.customer_pronoun.trim(),
      tone: p.tone,
      length: p.length,
      emoji: p.emoji,
      language: p.language,
      greeting: p.greeting.trim(),
      closing: p.closing.trim(),
      do: list(p.do),
      dont: list(p.dont),
      instructions: p.instructions.trim(),
      examples: p.examples
        .map((example) => ({ customer: example.customer.trim(), reply: example.reply.trim() }))
        .filter((example) => example.customer || example.reply),
    },
  };
}

export type PlaybookProblem = "braces" | "tooLong" | "tooMany" | "halfExample";

const chars = (value: string) => Array.from(value).length;

/** The first problem the API would reject, checked on normalized content. */
export function playbookProblem(content: PlaybookContent): PlaybookProblem | null {
  const p = content.persona;
  const texts: [string, number][] = [
    [p.self_pronoun, playbookLimits.pronoun],
    [p.customer_pronoun, playbookLimits.pronoun],
    [p.greeting, playbookLimits.phrase],
    [p.closing, playbookLimits.phrase],
    [p.instructions, playbookLimits.instructions],
    ...[...p.do, ...p.dont].map((item): [string, number] => [item, playbookLimits.listItem]),
    ...p.examples.flatMap((example): [string, number][] => [
      [example.customer, playbookLimits.exampleCustomer],
      [example.reply, playbookLimits.exampleReply],
    ]),
  ];
  if (texts.some(([text]) => /[{}]/.test(text))) return "braces";
  if (texts.some(([text, max]) => chars(text) > max)) return "tooLong";
  if (p.do.length > playbookLimits.listItems || p.dont.length > playbookLimits.listItems || p.examples.length > playbookLimits.examples) {
    return "tooMany";
  }
  if (p.examples.some((example) => !example.customer || !example.reply)) return "halfExample";
  return null;
}

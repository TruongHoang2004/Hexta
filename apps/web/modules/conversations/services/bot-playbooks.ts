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
  rules: 20,
  ruleName: 80,
  keywords: 10,
  keyword: 60,
  ruleText: 500,
} as const;

export const defaultHours: PlaybookHours = { timezone: "Asia/Ho_Chi_Minh", days: [1, 2, 3, 4, 5, 6], open: "08:00", close: "21:00" };

export function newRule(): PlaybookRule {
  return {
    id: "",
    name: "",
    enabled: true,
    when: { keywords: [], outside_hours: false, first_message: false, has_media: false, intents: [] },
    then: { action: "handoff", script_id: "", text: "" },
  };
}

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

export const customerIntents = ["purchase", "after_sales", "information"] as const;
export type CustomerIntent = (typeof customerIntents)[number];

export const ruleActions = ["reply_script", "handoff", "instruct", "require_review"] as const;
export type RuleAction = (typeof ruleActions)[number];

/** Opening hours for "outside hours" rules: days 1 (Monday) to 7 (Sunday), HH:MM in an IANA time zone. */
export interface PlaybookHours {
  timezone: string;
  days: number[];
  open: string;
  close: string;
}

/** A rule's condition: every set field must hold. Intents are checked on the AI's answer. */
export interface PlaybookRuleWhen {
  keywords: string[];
  outside_hours: boolean;
  first_message: boolean;
  has_media: boolean;
  intents: CustomerIntent[];
}

export interface PlaybookRule {
  /** Assigned by the API (rule_<n>) when empty. */
  id: string;
  name: string;
  enabled: boolean;
  when: PlaybookRuleWhen;
  then: { action: RuleAction; script_id: string; text: string };
}

export interface PlaybookContent {
  schema_version: 1;
  persona: PlaybookPersona;
  hours: PlaybookHours | null;
  /** Checked in order (tenant bot customization P2). */
  rules: PlaybookRule[];
  /** Live tools this bot may not use (tenant bot customization P4); empty means all of them. */
  disabled_tools: LiveTool[];
  /**
   * Knowledge tags this bot is limited to (tenant bot customization P5): products in these categories, documents with
   * these tags, plus everything untagged. Empty means all knowledge. Product search follows the same scope.
   */
  knowledge_tags: string[];
}

/** At most this many knowledge tags per playbook (API limit). */
export const playbookKnowledgeTagsMax = 20;

/** The comparison form of a knowledge tag, as the API matches it: lower case, single spaces. */
export function knowledgeTagKey(tag: string): string {
  return tag.trim().split(/\s+/).join(" ").toLowerCase();
}

/** Trims tags and drops empty ones and later duplicates (case and spacing ignored), as the API stores them. */
export function normalizeKnowledgeTags(tags: string[]): string[] {
  const seen = new Set<string>();
  const result: string[] = [];
  for (const tag of tags) {
    const value = tag.trim().split(/\s+/).join(" ");
    const key = knowledgeTagKey(value);
    if (!key || seen.has(key)) continue;
    seen.add(key);
    result.push(value);
  }
  return result;
}

export const liveTools = ["search_products", "get_stock", "get_order_status"] as const;
export type LiveTool = (typeof liveTools)[number];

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
  /** The content hash that last passed every test case (owner decision B7); "" when none did. */
  tests_content_hash: string;
  tests_passed_at: string | null;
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
    hours: null,
    rules: [],
    disabled_tools: [],
    knowledge_tags: [],
  };
}

const base = (tenant: string, bot: string) => `/api/v1/tenants/${tenant}/bots/${bot}/playbook`;

/** Bot playbook endpoints; every member reads, only the owner changes, and the API authorizes every call. */
export const botPlaybooks = {
  async get(tenant: string, bot: string, signal?: AbortSignal): Promise<BotPlaybook> {
    const res = await sdk.client.get<{ data: BotPlaybook }>(base(tenant, bot), { signal });
    return res.data.data;
  },
  /** Tags a playbook can limit knowledge to: active product categories and knowledge document tags. */
  async knowledgeTags(tenant: string, signal?: AbortSignal): Promise<string[]> {
    const res = await sdk.client.get<{ data: { tags: string[] } }>(`/api/v1/tenants/${tenant}/knowledge-tags`, { signal });
    return res.data.data.tags;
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
    hours: content.hours ? { ...content.hours, days: [...content.hours.days].sort((a, b) => a - b) } : null,
    disabled_tools: liveTools.filter((tool) => (content.disabled_tools ?? []).includes(tool)),
    knowledge_tags: normalizeKnowledgeTags(content.knowledge_tags ?? []),
    rules: (content.rules ?? []).map((rule) => ({
      ...rule,
      name: rule.name.trim(),
      when: { ...rule.when, keywords: list(rule.when.keywords) },
      then: {
        action: rule.then.action,
        script_id: rule.then.action === "reply_script" ? rule.then.script_id : "",
        text: rule.then.action === "instruct" ? rule.then.text.trim() : "",
      },
    })),
  };
}

export type PlaybookProblem = "braces" | "tooLong" | "tooMany" | "halfExample" | "ruleIncomplete" | "hoursMissing" | "badHours";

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
    ...content.rules.flatMap((rule): [string, number][] => [
      [rule.name, playbookLimits.ruleName],
      [rule.then.text, playbookLimits.ruleText],
      ...rule.when.keywords.map((keyword): [string, number] => [keyword, playbookLimits.keyword]),
    ]),
  ];
  if (texts.some(([text]) => /[{}]/.test(text))) return "braces";
  if (texts.some(([text, max]) => chars(text) > max)) return "tooLong";
  if (p.do.length > playbookLimits.listItems || p.dont.length > playbookLimits.listItems || p.examples.length > playbookLimits.examples) {
    return "tooMany";
  }
  if (p.examples.some((example) => !example.customer || !example.reply)) return "halfExample";
  if (content.rules.length > playbookLimits.rules || content.rules.some((rule) => rule.when.keywords.length > playbookLimits.keywords)) {
    return "tooMany";
  }
  const hours = content.hours;
  if (hours && (!hours.timezone || hours.days.length === 0 || !/^\d{2}:\d{2}$/.test(hours.open) || !/^\d{2}:\d{2}$/.test(hours.close) || hours.open >= hours.close)) {
    return "badHours";
  }
  for (const rule of content.rules) {
    const w = rule.when;
    if (w.outside_hours && !hours) return "hoursMissing";
    const hasCondition = w.keywords.length > 0 || w.outside_hours || w.first_message || w.has_media || w.intents.length > 0;
    const incomplete =
      !hasCondition ||
      (rule.then.action === "reply_script" && !rule.then.script_id) ||
      (rule.then.action === "instruct" && (!rule.then.text || w.intents.length > 0));
    if (incomplete) return "ruleIncomplete";
  }
  return null;
}

/** Who may edit bot playbooks, use the playground and manage test cases (owner decision B4). */
export interface BotConfigureAccess {
  can_configure: boolean;
  owner: boolean;
}

export interface BotConfigureGrant {
  user_id: string;
  granted_by: string;
  created_at: string;
}

const permissionBase = (tenant: string) => `/api/v1/tenants/${tenant}/bot-permissions`;

/** Delegated bot configure permission; every member reads their own access, only the owner lists and changes grants. */
export const botConfigurePermissions = {
  async me(tenant: string, signal?: AbortSignal): Promise<BotConfigureAccess> {
    const res = await sdk.client.get<{ data: BotConfigureAccess }>(`${permissionBase(tenant)}/me`, { signal });
    return res.data.data;
  },
  async list(tenant: string, signal?: AbortSignal): Promise<BotConfigureGrant[]> {
    const res = await sdk.client.get<{ data: { items: BotConfigureGrant[] } }>(permissionBase(tenant), { signal });
    return res.data.data.items;
  },
  async set(tenant: string, userID: string, granted: boolean): Promise<BotConfigureGrant[]> {
    const res = await sdk.client.put<{ data: { items: BotConfigureGrant[] } }>(`${permissionBase(tenant)}/${encodeURIComponent(userID)}`, { granted });
    return res.data.data.items;
  },
};

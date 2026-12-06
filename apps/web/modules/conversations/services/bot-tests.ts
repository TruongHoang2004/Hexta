import { sdk } from "@/lib/sdk";
import type { CustomerIntent } from "./bot-playbooks";

export type TestRoute = "script" | "answer" | "clarify" | "handoff";
export const testRoutes: readonly TestRoute[] = ["script", "answer", "clarify", "handoff"];

export interface TestTurn {
  role: "customer" | "shop";
  text: string;
}

/** What a test case expects; empty fields are not checked. */
export interface TestExpect {
  route: TestRoute | "";
  intent: CustomerIntent | "";
  must_contain: string[];
  must_not_contain: string[];
  rule_id: string;
}

export interface TestCaseContent {
  conversation: TestTurn[];
  message: string;
  expect: TestExpect;
}

export interface BotTestCase {
  id: string;
  name: string;
  content: TestCaseContent;
  version: number;
  updated_at: string;
}

/** What the bot would do for a sample message; nothing was sent. */
export interface PlaygroundResult {
  content_hash: string;
  route: TestRoute;
  text: string;
  reason: string;
  handoff_reason?: string;
  customer_intent?: CustomerIntent;
  requires_review: boolean;
  script_version_id?: string;
  cited_source_ids: string[];
  /** Playbook rule IDs that shaped the decision. */
  rules: string[];
  simulated: boolean;
}

export interface TestCaseResult {
  case_id: string;
  name: string;
  passed: boolean;
  failures: TestFailure[];
  result: PlaygroundResult;
}

/**
 * One expectation a test case did not meet. route/intent: expected and actual values (actual empty when the result has
 * none); rule: expected is the rule ID; missing_phrase/forbidden_phrase: expected is the phrase; rate_limited/run_error:
 * the case could not run.
 */
export interface TestFailure {
  code: "route" | "intent" | "rule" | "missing_phrase" | "forbidden_phrase" | "rate_limited" | "run_error";
  expected: string;
  actual: string;
}

export interface TestRun {
  which: Which;
  content_hash: string;
  passed: boolean;
  /** The content is now the bot's tested content, which automatic AI answers need. */
  recorded: boolean;
  results: TestCaseResult[];
}

export type Which = "draft" | "active";

export function emptyTestCase(): TestCaseContent {
  return { conversation: [], message: "", expect: { route: "", intent: "", must_contain: [], must_not_contain: [], rule_id: "" } };
}

const base = (tenant: string, bot: string) => `/api/v1/tenants/${tenant}/bots/${bot}`;

/** Playground and test case endpoints; the owner writes and runs, every member reads the cases. */
export const botTests = {
  async playground(tenant: string, bot: string, which: Which, conversation: TestTurn[], message: string): Promise<PlaygroundResult> {
    const res = await sdk.client.post<{ data: PlaygroundResult }>(`${base(tenant, bot)}/playground`, { which, conversation, message });
    return res.data.data;
  },
  async list(tenant: string, bot: string, signal?: AbortSignal): Promise<BotTestCase[]> {
    const res = await sdk.client.get<{ data: { items: BotTestCase[] } }>(`${base(tenant, bot)}/tests`, { signal });
    return res.data.data.items;
  },
  async create(tenant: string, bot: string, name: string, content: TestCaseContent): Promise<BotTestCase> {
    const res = await sdk.client.post<{ data: BotTestCase }>(`${base(tenant, bot)}/tests`, { name, content });
    return res.data.data;
  },
  /** expected_version is the case's version last read; a stale version is 409. */
  async update(tenant: string, bot: string, test: BotTestCase, name: string, content: TestCaseContent): Promise<BotTestCase> {
    const res = await sdk.client.put<{ data: BotTestCase }>(`${base(tenant, bot)}/tests/${test.id}`, {
      name,
      content,
      expected_version: test.version,
    });
    return res.data.data;
  },
  async remove(tenant: string, bot: string, test: BotTestCase): Promise<BotTestCase[]> {
    const res = await sdk.client.delete<{ data: { items: BotTestCase[] } }>(`${base(tenant, bot)}/tests/${test.id}`, {
      params: { expected_version: test.version },
    });
    return res.data.data.items;
  },
  /** Runs every case on the draft or published playbook; it can take a minute or two. */
  async run(tenant: string, bot: string, which: Which): Promise<TestRun> {
    const res = await sdk.client.post<{ data: TestRun }>(`${base(tenant, bot)}/tests/run`, { which }, { timeout: 180_000 });
    return res.data.data;
  },
};

/** Trims texts and drops empty turns and phrases, as the API stores them. */
export function normalizeTestCase(content: TestCaseContent): TestCaseContent {
  const phrases = (values: string[]) => values.map((value) => value.trim()).filter(Boolean);
  return {
    conversation: content.conversation.map((turn) => ({ ...turn, text: turn.text.trim() })).filter((turn) => turn.text),
    message: content.message.trim(),
    expect: {
      route: content.expect.route,
      intent: content.expect.intent,
      must_contain: phrases(content.expect.must_contain),
      must_not_contain: phrases(content.expect.must_not_contain),
      rule_id: content.expect.rule_id.trim(),
    },
  };
}

export type TestProblem = "noMessage" | "noExpectation" | "braces";

/** The first problem the API would reject, checked on normalized content. */
export function testCaseProblem(name: string, content: TestCaseContent): TestProblem | null {
  const texts = [name, content.message, ...content.conversation.map((turn) => turn.text), ...content.expect.must_contain, ...content.expect.must_not_contain];
  if (texts.some((text) => /[{}]/.test(text))) return "braces";
  if (!content.message || !name.trim()) return "noMessage";
  const e = content.expect;
  if (!e.route && !e.intent && !e.rule_id && e.must_contain.length === 0 && e.must_not_contain.length === 0) return "noExpectation";
  return null;
}

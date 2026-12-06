"use client";

import { Button, Input } from "@hexta/ui";
import { Field, Picker } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { PlaybookRule } from "../../services/bot-playbooks";
import { customerIntents } from "../../services/bot-playbooks";
import { testRoutes, type TestCaseContent, type TestExpect, type TestProblem } from "../../services/bot-tests";
import { PlaybookConversationField } from "./playbook-conversation-field";

const any = "any";

interface Props {
  name: string;
  content: TestCaseContent;
  rules: PlaybookRule[];
  problem: TestProblem | null;
  busy: boolean;
  onChange: (patch: { name?: string; content?: TestCaseContent }) => void;
  onSave: () => void;
  onCancel: () => void;
}

/** One test case: a sample conversation, the customer's message and what the bot is expected to do. */
export function PlaybookTestForm({ name, content, rules, problem, busy, onChange, onSave, onCancel }: Props) {
  const t = useT();
  const expect = (patch: Partial<TestExpect>) => onChange({ content: { ...content, expect: { ...content.expect, ...patch } } });
  return (
    <form
      className="space-y-3 rounded-lg border border-border bg-background p-3"
      onSubmit={(event) => {
        event.preventDefault();
        onSave();
      }}
    >
      <Field title={t("botsInboxes.playbook.tests.name")}>
        <Input aria-label={t("botsInboxes.playbook.tests.name")} value={name} maxLength={80} disabled={busy} onChange={(e) => onChange({ name: e.target.value })} />
      </Field>
      <PlaybookConversationField turns={content.conversation} readOnly={busy} onChange={(conversation) => onChange({ content: { ...content, conversation } })} />
      <Field title={t("botsInboxes.playbook.play.message")}>
        <Input aria-label={t("botsInboxes.playbook.play.message")} value={content.message} maxLength={1000} disabled={busy} onChange={(e) => onChange({ content: { ...content, message: e.target.value } })} />
      </Field>
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">{t("botsInboxes.playbook.tests.expect")}</legend>
        <div className="grid gap-3 sm:grid-cols-2">
          <Field title={t("botsInboxes.playbook.tests.route")}>
            <Picker
              aria-label={t("botsInboxes.playbook.tests.route")}
              options={[{ value: any, label: t("botsInboxes.playbook.tests.any") }, ...testRoutes.map((route) => ({ value: route, label: t(`botsInboxes.playbook.route.${route}`) }))]}
              value={content.expect.route || any}
              disabled={busy}
              onChange={(value) => expect({ route: testRoutes.find((route) => route === value) ?? "" })}
            />
          </Field>
          <Field title={t("botsInboxes.playbook.tests.intent")}>
            <Picker
              aria-label={t("botsInboxes.playbook.tests.intent")}
              options={[{ value: any, label: t("botsInboxes.playbook.tests.any") }, ...customerIntents.map((intent) => ({ value: intent, label: t(`desk.intent.${intent}`) }))]}
              value={content.expect.intent || any}
              disabled={busy}
              onChange={(value) => expect({ intent: customerIntents.find((intent) => intent === value) ?? "" })}
            />
          </Field>
        </div>
        <Field title={t("botsInboxes.playbook.tests.rule")}>
          <Picker
            aria-label={t("botsInboxes.playbook.tests.rule")}
            options={[{ value: any, label: t("botsInboxes.playbook.tests.any") }, ...rules.filter((rule) => rule.id).map((rule) => ({ value: rule.id, label: rule.name || rule.id }))]}
            value={content.expect.rule_id || any}
            disabled={busy}
            onChange={(value) => expect({ rule_id: value === any ? "" : value })}
          />
        </Field>
        <Field title={t("botsInboxes.playbook.tests.mustContain")}>
          <Input aria-label={t("botsInboxes.playbook.tests.mustContain")} value={content.expect.must_contain.join(",")} disabled={busy} onChange={(e) => expect({ must_contain: e.target.value.split(",") })} />
        </Field>
        <Field title={t("botsInboxes.playbook.tests.mustNotContain")}>
          <Input aria-label={t("botsInboxes.playbook.tests.mustNotContain")} value={content.expect.must_not_contain.join(",")} disabled={busy} onChange={(e) => expect({ must_not_contain: e.target.value.split(",") })} />
        </Field>
      </fieldset>
      {problem && (
        <p role="alert" className="text-sm text-error">
          {t(`botsInboxes.playbook.tests.problems.${problem}`)}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={busy || problem !== null}>
          {busy ? t("botsInboxes.saving") : t("common.save")}
        </Button>
        <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}

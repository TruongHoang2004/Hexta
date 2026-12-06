"use client";

import { Button, Input, Textarea } from "@hexta/ui";
import { Field } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { playbookLimits, type PlaybookExample } from "../../services/bot-playbooks";

interface Props {
  examples: PlaybookExample[];
  readOnly: boolean;
  onChange: (examples: PlaybookExample[]) => void;
}

/** Sample exchanges in the shop's style: the AI copies their style, never their facts. */
export function PlaybookExamplesField({ examples, readOnly, onChange }: Props) {
  const t = useT();
  const update = (index: number, patch: Partial<PlaybookExample>) =>
    onChange(examples.map((example, i) => (i === index ? { ...example, ...patch } : example)));
  return (
    <fieldset className="space-y-3">
      <legend className="text-sm font-semibold">{t("botsInboxes.playbook.examplesTitle")}</legend>
      <p className="text-xs text-muted">{t("botsInboxes.playbook.examplesHint")}</p>
      {examples.map((example, index) => (
        <div key={index} className="space-y-2 rounded-lg border border-border p-3">
          <Field title={t("botsInboxes.playbook.exampleCustomer", { n: index + 1 })}>
            <Input
              value={example.customer}
              maxLength={playbookLimits.exampleCustomer}
              readOnly={readOnly}
              onChange={(event) => update(index, { customer: event.target.value })}
            />
          </Field>
          <Field title={t("botsInboxes.playbook.exampleReply")}>
            <Textarea
              className="min-h-16"
              value={example.reply}
              readOnly={readOnly}
              onChange={(event) => update(index, { reply: event.target.value })}
            />
          </Field>
          {!readOnly && (
            <Button type="button" variant="outline" size="sm" onClick={() => onChange(examples.filter((_, i) => i !== index))}>
              {t("botsInboxes.playbook.removeExample")}
            </Button>
          )}
        </div>
      ))}
      {!readOnly && examples.length < playbookLimits.examples && (
        <Button type="button" variant="outline" size="sm" onClick={() => onChange([...examples, { customer: "", reply: "" }])}>
          {t("botsInboxes.playbook.addExample")}
        </Button>
      )}
    </fieldset>
  );
}

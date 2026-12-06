"use client";

import { Textarea } from "@hexta/ui";
import { Field } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { playbookLimits, type PlaybookPersona } from "../../services/bot-playbooks";

interface Props {
  persona: PlaybookPersona;
  readOnly: boolean;
  onChange: (patch: Partial<PlaybookPersona>) => void;
}

/** Playbook do/don't lists (one item per line) and the shop's free-text guidance. */
export function PlaybookRulesFields({ persona, readOnly, onChange }: Props) {
  const t = useT();
  const list = (field: "do" | "dont") => (
    <Field title={t(`botsInboxes.playbook.${field}`)}>
      <Textarea
        className="min-h-24"
        value={persona[field].join("\n")}
        readOnly={readOnly}
        placeholder={t(`botsInboxes.playbook.${field}Placeholder`)}
        onChange={(event) => onChange({ [field]: event.target.value.split("\n") })}
      />
      <span className="block text-xs font-normal text-muted">
        {t("botsInboxes.playbook.listHint", { max: playbookLimits.listItems, chars: playbookLimits.listItem })}
      </span>
    </Field>
  );
  return (
    <fieldset className="space-y-3">
      <legend className="text-sm font-semibold">{t("botsInboxes.playbook.rulesTitle")}</legend>
      <div className="grid gap-3 sm:grid-cols-2">
        {list("do")}
        {list("dont")}
      </div>
      <Field title={t("botsInboxes.playbook.instructions")}>
        <Textarea
          className="min-h-32"
          value={persona.instructions}
          readOnly={readOnly}
          placeholder={t("botsInboxes.playbook.instructionsPlaceholder")}
          onChange={(event) => onChange({ instructions: event.target.value })}
        />
        <span className="block text-xs font-normal text-muted">
          {t("botsInboxes.playbook.counter", { count: Array.from(persona.instructions.trim()).length, max: playbookLimits.instructions })}
        </span>
      </Field>
    </fieldset>
  );
}

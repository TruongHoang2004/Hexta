"use client";

import { Input } from "@hexta/ui";
import { Field, Picker } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import {
  playbookEmojis,
  playbookLanguages,
  playbookLengths,
  playbookLimits,
  playbookTones,
  type PlaybookPersona,
} from "../../services/bot-playbooks";

// The pickers' "not set" choice; the API stores it as "".
const unset = "default";

interface Props {
  persona: PlaybookPersona;
  readOnly: boolean;
  onChange: (patch: Partial<PlaybookPersona>) => void;
}

/** Playbook persona basics: how the bot and the customer are addressed, tone, length, emoji, language, greeting. */
export function PlaybookStyleFields({ persona, readOnly, onChange }: Props) {
  const t = useT();
  const choice = (field: "tone" | "length" | "emoji" | "language", options: { value: string; label: string }[]) => (
    <Field title={t(`botsInboxes.playbook.${field}`)}>
      <Picker
        options={[{ value: unset, label: t("botsInboxes.playbook.default") }, ...options]}
        value={persona[field] || unset}
        disabled={readOnly}
        onChange={(value) => onChange({ [field]: options.some((option) => option.value === value) ? value : "" })}
      />
    </Field>
  );
  const text = (field: "self_pronoun" | "customer_pronoun" | "greeting" | "closing", max: number) => (
    <Field title={t(`botsInboxes.playbook.${field}`)}>
      <Input
        value={persona[field]}
        maxLength={max}
        readOnly={readOnly}
        placeholder={t(`botsInboxes.playbook.${field}Placeholder`)}
        onChange={(event) => onChange({ [field]: event.target.value })}
      />
    </Field>
  );
  return (
    <fieldset className="space-y-3">
      <legend className="text-sm font-semibold">{t("botsInboxes.playbook.styleTitle")}</legend>
      <div className="grid gap-3 sm:grid-cols-2">
        {text("self_pronoun", playbookLimits.pronoun)}
        {text("customer_pronoun", playbookLimits.pronoun)}
        {choice("tone", playbookTones.map((value) => ({ value, label: t(`botsInboxes.playbook.toneOptions.${value}`) })))}
        {choice("length", playbookLengths.map((value) => ({ value, label: t(`botsInboxes.playbook.lengthOptions.${value}`) })))}
        {choice("emoji", playbookEmojis.map((value) => ({ value, label: t(`botsInboxes.playbook.emojiOptions.${value}`) })))}
        {choice("language", playbookLanguages.map((value) => ({ value, label: t(`botsInboxes.playbook.languageOptions.${value}`) })))}
      </div>
      {text("greeting", playbookLimits.phrase)}
      {text("closing", playbookLimits.phrase)}
    </fieldset>
  );
}

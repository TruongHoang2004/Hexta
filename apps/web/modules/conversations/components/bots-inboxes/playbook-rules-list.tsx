"use client";

import { Button } from "@hexta/ui";
import { useT } from "@/lib/i18n/provider";
import type { ScriptSummary } from "@/modules/scripts";
import { newRule, playbookLimits, type PlaybookRule } from "../../services/bot-playbooks";
import { PlaybookRuleCard } from "./playbook-rule-card";

interface Props {
  rules: PlaybookRule[];
  scripts: ScriptSummary[];
  readOnly: boolean;
  onChange: (rules: PlaybookRule[]) => void;
}

/** The playbook's rules, checked in order (tenant bot customization P2). */
export function PlaybookRulesList({ rules, scripts, readOnly, onChange }: Props) {
  const t = useT();
  const move = (index: number, offset: -1 | 1) => {
    const next = [...rules];
    const [item] = next.splice(index, 1);
    next.splice(index + offset, 0, item);
    onChange(next);
  };
  return (
    <fieldset className="space-y-3">
      <legend className="text-sm font-semibold">{t("botsInboxes.playbook.rulesListTitle")}</legend>
      <p className="text-xs text-muted">{t("botsInboxes.playbook.rulesListHint")}</p>
      {rules.map((rule, index) => (
        <PlaybookRuleCard
          key={index}
          rule={rule}
          index={index}
          count={rules.length}
          scripts={scripts}
          readOnly={readOnly}
          onChange={(value) => onChange(rules.map((item, i) => (i === index ? value : item)))}
          onRemove={() => onChange(rules.filter((_, i) => i !== index))}
          onMove={(offset) => move(index, offset)}
        />
      ))}
      {!readOnly && rules.length < playbookLimits.rules && (
        <Button type="button" variant="outline" size="sm" onClick={() => onChange([...rules, newRule()])}>
          {t("botsInboxes.playbook.rule.add")}
        </Button>
      )}
    </fieldset>
  );
}

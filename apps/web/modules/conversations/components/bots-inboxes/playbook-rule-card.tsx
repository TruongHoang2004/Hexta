"use client";

import { Button, Checkbox, Input, Textarea } from "@hexta/ui";
import { Field, Picker } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { ScriptSummary } from "@/modules/scripts";
import { customerIntents, playbookLimits, ruleActions, type PlaybookRule, type RuleAction } from "../../services/bot-playbooks";

interface Props {
  rule: PlaybookRule;
  index: number;
  count: number;
  scripts: ScriptSummary[];
  readOnly: boolean;
  onChange: (rule: PlaybookRule) => void;
  onRemove: () => void;
  onMove: (offset: -1 | 1) => void;
}

/** One "when … then …" rule of a bot's playbook. */
export function PlaybookRuleCard({ rule, index, count, scripts, readOnly, onChange, onRemove, onMove }: Props) {
  const t = useT();
  const when = (patch: Partial<PlaybookRule["when"]>) => onChange({ ...rule, when: { ...rule.when, ...patch } });
  const then = (patch: Partial<PlaybookRule["then"]>) => onChange({ ...rule, then: { ...rule.then, ...patch } });
  const flags = ["outside_hours", "first_message", "has_media"] as const;
  const scriptOptions = scripts.map((script) => ({ value: script.id, label: script.name }));
  if (rule.then.script_id && !scripts.some((script) => script.id === rule.then.script_id)) {
    scriptOptions.push({ value: rule.then.script_id, label: t("botsInboxes.playbook.rule.unknownScript") });
  }
  return (
    <div className="space-y-3 rounded-lg border border-border p-3">
      <div className="flex flex-wrap items-end gap-3">
        <div className="min-w-48 flex-1">
          <Field title={t("botsInboxes.playbook.rule.name", { n: index + 1 })}>
            <Input value={rule.name} maxLength={playbookLimits.ruleName} readOnly={readOnly} onChange={(e) => onChange({ ...rule, name: e.target.value })} />
          </Field>
        </div>
        <label className="flex items-center gap-2 pb-2 text-sm">
          <Checkbox checked={rule.enabled} disabled={readOnly} onCheckedChange={(checked) => onChange({ ...rule, enabled: checked === true })} />
          {t("botsInboxes.playbook.rule.enabled")}
        </label>
      </div>
      <fieldset className="space-y-2">
        <legend className="text-xs font-semibold uppercase text-muted">{t("botsInboxes.playbook.rule.when")}</legend>
        <Field title={t("botsInboxes.playbook.rule.keywords")}>
          <Input
            value={rule.when.keywords.join(",")}
            readOnly={readOnly}
            placeholder={t("botsInboxes.playbook.rule.keywordsPlaceholder")}
            onChange={(e) => when({ keywords: e.target.value.split(",") })}
          />
        </Field>
        <div className="flex flex-wrap gap-4">
          {flags.map((flag) => (
            <label key={flag} className="flex items-center gap-2 text-sm">
              <Checkbox checked={rule.when[flag]} disabled={readOnly} onCheckedChange={(checked) => when({ [flag]: checked === true })} />
              {t(`botsInboxes.playbook.rule.${flag}`)}
            </label>
          ))}
        </div>
        <div role="group" aria-label={t("botsInboxes.playbook.rule.intents")} className="flex flex-wrap items-center gap-4 text-sm">
          <span className="text-muted">{t("botsInboxes.playbook.rule.intents")}</span>
          {customerIntents.map((intent) => (
            <label key={intent} className="flex items-center gap-2">
              <Checkbox
                checked={rule.when.intents.includes(intent)}
                disabled={readOnly}
                onCheckedChange={(checked) =>
                  when({ intents: checked === true ? [...rule.when.intents, intent] : rule.when.intents.filter((i) => i !== intent) })
                }
              />
              {t(`desk.intent.${intent}`)}
            </label>
          ))}
        </div>
      </fieldset>
      <fieldset className="space-y-2">
        <legend className="text-xs font-semibold uppercase text-muted">{t("botsInboxes.playbook.rule.then")}</legend>
        <Picker
          options={ruleActions.map((action) => ({ value: action, label: t(`botsInboxes.playbook.rule.actions.${action}`) }))}
          value={rule.then.action}
          disabled={readOnly}
          onChange={(value) => {
            const action = ruleActions.find((item) => item === value);
            if (action) then({ action: action as RuleAction });
          }}
        />
        {rule.then.action === "reply_script" && (
          <Picker
            options={scriptOptions}
            value={rule.then.script_id}
            placeholder={t("botsInboxes.playbook.rule.scriptPlaceholder")}
            disabled={readOnly}
            onChange={(value) => then({ script_id: value })}
          />
        )}
        {rule.then.action === "instruct" && (
          <Textarea
            className="min-h-16"
            value={rule.then.text}
            readOnly={readOnly}
            aria-label={t("botsInboxes.playbook.rule.instructText")}
            placeholder={t("botsInboxes.playbook.rule.instructPlaceholder")}
            onChange={(e) => then({ text: e.target.value })}
          />
        )}
        <p className="text-xs text-muted">{t(`botsInboxes.playbook.rule.hints.${rule.then.action}`)}</p>
      </fieldset>
      {!readOnly && (
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="outline" size="sm" disabled={index === 0} onClick={() => onMove(-1)}>
            {t("botsInboxes.playbook.rule.up")}
          </Button>
          <Button type="button" variant="outline" size="sm" disabled={index === count - 1} onClick={() => onMove(1)}>
            {t("botsInboxes.playbook.rule.down")}
          </Button>
          <Button type="button" variant="outline" size="sm" onClick={onRemove}>
            {t("botsInboxes.playbook.rule.remove")}
          </Button>
        </div>
      )}
    </div>
  );
}

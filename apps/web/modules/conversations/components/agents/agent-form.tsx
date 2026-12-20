"use client";

import { Button, Checkbox, Input } from "@hexta/ui";
import { Field, Picker } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { AgentForm as AgentFormValue } from "../../hooks/use-agents-editor";
import { agentLimits } from "../../services/agent-forms";
import type { Team } from "../../services/agents";

interface Props {
  form: AgentFormValue;
  teams: Team[];
  valid: boolean;
  busy: boolean;
  onChange: (patch: Partial<AgentFormValue>) => void;
  onSave: () => void;
  onCancel: () => void;
}

/** Owner form for a new or edited routing agent: kind (fixed after creation), name, team, bot state, window, default. */
export function AgentForm({ form, teams, valid, busy, onChange, onSave, onCancel }: Props) {
  const t = useT();
  const creating = !form.id;
  const bot = form.kind === "ai";
  return (
    <form
      aria-labelledby="agent-form"
      className="space-y-4 rounded-xl border border-border bg-surface p-5"
      onSubmit={(event) => {
        event.preventDefault();
        if (valid) onSave();
      }}
    >
      <h3 id="agent-form" className="font-semibold">
        {creating ? t("agents.agent.createTitle") : t("agents.agent.editTitle")}
      </h3>
      <Field title={t("agents.agent.kind")}>
        <Picker
          options={[
            { value: "ai", label: t("agents.kind.ai") },
            { value: "team", label: t("agents.kind.team") },
          ]}
          value={form.kind}
          disabled={busy || !creating}
          onChange={(value) => onChange({ kind: value === "team" ? "team" : "ai" })}
        />
        <span className="block text-xs font-normal text-muted">{t(`agents.kindHint.${form.kind}`)}</span>
      </Field>
      <Field title={t("agents.agent.name")}>
        <Input value={form.name} maxLength={agentLimits.name} disabled={busy} required onChange={(e) => onChange({ name: e.target.value })} />
      </Field>
      <Field title={t("agents.agent.team")}>
        <Picker
          options={teams.map((team) => ({ value: team.id, label: team.name }))}
          value={form.team_id}
          disabled={busy}
          onChange={(value) => onChange({ team_id: value })}
        />
        <span className="block text-xs font-normal text-muted">{bot ? t("agents.agent.teamHintAi") : t("agents.agent.teamHintTeam")}</span>
      </Field>
      {bot && (
        <>
          <label className="flex items-start gap-2 text-sm">
            <Checkbox checked={form.enabled} disabled={busy} onCheckedChange={(checked) => onChange({ enabled: checked === true })} />
            <span>
              {t("agents.agent.enabled")}
              <span className="block text-xs text-muted">{t("agents.agent.enabledHint")}</span>
            </span>
          </label>
          <label className="flex items-start gap-2 text-sm">
            <Checkbox checked={form.review_required} disabled={busy} onCheckedChange={(checked) => onChange({ review_required: checked === true })} />
            <span>
              {t("agents.agent.review")}
              <span className="block text-xs text-muted">{t("agents.agent.reviewHint")}</span>
            </span>
          </label>
        </>
      )}
      <Field title={t("agents.agent.hours")}>
        <Input
          type="number"
          min={agentLimits.minHours}
          max={agentLimits.maxHours}
          value={Number.isNaN(form.hours) ? "" : form.hours}
          disabled={busy}
          onChange={(e) => onChange({ hours: e.target.valueAsNumber })}
        />
        <span className="block text-xs font-normal text-muted">{t("agents.agent.hoursHint", { min: agentLimits.minHours, max: agentLimits.maxHours })}</span>
      </Field>
      <label className="flex items-start gap-2 text-sm">
        <Checkbox
          checked={form.is_default}
          disabled={busy || form.was_default}
          onCheckedChange={(checked) => onChange({ is_default: checked === true })}
        />
        <span>
          {t("agents.agent.default")}
          <span className="block text-xs text-muted">{t("agents.agent.defaultHint")}</span>
        </span>
      </label>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={busy || !valid}>
          {busy ? t("agents.saving") : t("common.save")}
        </Button>
        <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}

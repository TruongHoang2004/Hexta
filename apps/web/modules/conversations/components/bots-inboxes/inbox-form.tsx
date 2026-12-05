"use client";

import { Button, Input } from "@hexta/ui";
import { Field, inputClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { InboxForm as InboxFormValue } from "../../hooks/use-bots-inboxes-editor";
import { botInboxLimits } from "../../services/bot-inbox-forms";
import type { Responder, Team } from "../../services/bots-inboxes";

interface Props {
  form: InboxFormValue;
  responders: Responder[];
  teams: Team[];
  valid: boolean;
  busy: boolean;
  onChange: (patch: Partial<InboxFormValue>) => void;
  onSave: () => void;
  onCancel: () => void;
}

/** Owner form for a new or edited inbox: name, the bot that replies on its channels, fallback team and inactivity window. */
export function InboxForm({ form, responders, teams, valid, busy, onChange, onSave, onCancel }: Props) {
  const t = useT();
  return (
    <form
      aria-labelledby="inbox-form"
      className="space-y-4 rounded-xl border border-border bg-surface p-5"
      onSubmit={(event) => {
        event.preventDefault();
        if (valid) onSave();
      }}
    >
      <h3 id="inbox-form" className="font-semibold">
        {form.id ? t("botsInboxes.inbox.editTitle") : t("botsInboxes.inbox.createTitle")}
      </h3>
      <Field title={t("botsInboxes.inbox.name")}>
        <Input value={form.name} maxLength={botInboxLimits.name} disabled={busy} required onChange={(e) => onChange({ name: e.target.value })} />
      </Field>
      <Field title={t("botsInboxes.inbox.bot")}>
        <select
          className={inputClass}
          value={form.first_agent_id}
          disabled={busy}
          onChange={(e) => onChange({ first_agent_id: e.target.value })}
        >
          <option value="">{t("botsInboxes.inbox.noBot")}</option>
          <optgroup label={t("botsInboxes.inbox.botsGroup")}>
            {responders
              .filter((r) => r.kind !== "person")
              .map((bot) => (
                <option key={bot.agent_id} value={bot.agent_id}>
                  {bot.enabled ? bot.name : t("botsInboxes.inbox.disabledBot", { name: bot.name })}
                </option>
              ))}
          </optgroup>
          <optgroup label={t("botsInboxes.inbox.peopleGroup")}>
            {responders
              .filter((r) => r.kind === "person")
              .map((person) => (
                <option key={person.agent_id} value={person.agent_id}>
                  {person.name}
                </option>
              ))}
          </optgroup>
        </select>
      </Field>
      <Field title={t("botsInboxes.inbox.team")}>
        <select
          className={inputClass}
          value={form.fallback_team_id}
          disabled={busy}
          required
          onChange={(e) => onChange({ fallback_team_id: e.target.value })}
        >
          {teams.map((team) => (
            <option key={team.id} value={team.id}>
              {team.name}
            </option>
          ))}
        </select>
      </Field>
      <Field title={t("botsInboxes.inbox.hours")}>
        <Input
          type="number"
          inputMode="numeric"
          min={botInboxLimits.minHours}
          max={botInboxLimits.maxHours}
          step={1}
          value={Number.isNaN(form.hours) ? "" : form.hours}
          disabled={busy}
          required
          aria-describedby="inbox-hours-hint"
          onChange={(e) => onChange({ hours: e.target.valueAsNumber })}
        />
        <span id="inbox-hours-hint" className="block text-xs font-normal text-muted">
          {t("botsInboxes.inbox.hoursHint", { min: botInboxLimits.minHours, max: botInboxLimits.maxHours })}
        </span>
      </Field>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={busy || !valid}>
          {busy ? t("botsInboxes.saving") : t("common.save")}
        </Button>
        <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}

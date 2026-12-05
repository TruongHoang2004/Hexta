"use client";

import { Button, Input } from "@hexta/ui";
import { Field, Picker, type PickerOption } from "@/components/primitives";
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
  // Bots of every kind an inbox can name; the kind is shown under each name.
  const botOptions: PickerOption[] = [
    { value: "", label: t("botsInboxes.inbox.noBot") },
    // A member is named through a team bot (owner decision 2026-12-06); an inbox still naming a member keeps it.
    ...responders.filter((item) => item.kind !== "person" || item.agent_id === form.first_agent_id).map((item) => ({
      value: item.agent_id,
      label: item.enabled ? item.name : t("botsInboxes.inbox.disabledBot", { name: item.name }),
      description: item.kind === "person" ? t("botsInboxes.inbox.peopleGroup") : t(`botsInboxes.brain.${item.kind}`),
    })),
  ];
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
        <Picker
          options={botOptions}
          value={form.first_agent_id}
          disabled={busy}
          onChange={(value) => onChange({ first_agent_id: value })}
        />
      </Field>
      <Field title={t("botsInboxes.inbox.team")}>
        <Picker
          options={teams.map((team) => ({ value: team.id, label: team.name }))}
          value={form.fallback_team_id}
          disabled={busy}
          onChange={(value) => onChange({ fallback_team_id: value })}
        />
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

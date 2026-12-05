"use client";

import { Button, Checkbox, Input } from "@hexta/ui";
import { Field } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { TeamForm as TeamFormValue } from "../../hooks/use-bots-inboxes-editor";
import { botInboxLimits } from "../../services/bot-inbox-forms";
import type { Responder } from "../../services/bots-inboxes";

interface Props {
  form: TeamFormValue;
  /** Active members that can join a team (person responders). */
  people: Responder[];
  valid: boolean;
  busy: boolean;
  onChange: (patch: Partial<TeamFormValue>) => void;
  onSave: () => void;
  onCancel: () => void;
}

/** Owner form for a new or edited staff team: its name and one or more members. */
export function TeamForm({
  form,
  people,
  valid,
  busy,
  onChange,
  onSave,
  onCancel,
}: Props) {
  const t = useT();
  const toggle = (agent: string, on: boolean) =>
    onChange({
      agent_ids: on
        ? [...form.agent_ids, agent]
        : form.agent_ids.filter((id) => id !== agent),
    });
  return (
    <form
      aria-labelledby="team-form"
      className="space-y-4 rounded-xl border border-border bg-surface p-5"
      onSubmit={(event) => {
        event.preventDefault();
        if (valid) onSave();
      }}
    >
      <h3 id="team-form" className="font-semibold">
        {form.id
          ? t("botsInboxes.team.editTitle")
          : t("botsInboxes.team.createTitle")}
      </h3>
      <Field title={t("botsInboxes.team.name")}>
        <Input
          value={form.name}
          maxLength={botInboxLimits.name}
          disabled={busy}
          required
          onChange={(e) => onChange({ name: e.target.value })}
        />
      </Field>
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">
          {t("botsInboxes.team.members")}
        </legend>
        <p className="text-xs text-muted">
          {t("botsInboxes.team.membersHint")}
        </p>
        {people.map((person) => (
          <label
            key={person.agent_id}
            className="flex items-center gap-2 text-sm"
          >
            <Checkbox
              checked={form.agent_ids.includes(person.agent_id)}
              disabled={busy}
              onCheckedChange={(checked) =>
                toggle(person.agent_id, checked === true)
              }
            />
            <span>{person.name}</span>
          </label>
        ))}
      </fieldset>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={busy || !valid}>
          {busy ? t("botsInboxes.saving") : t("common.save")}
        </Button>
        <Button
          type="button"
          variant="outline"
          disabled={busy}
          onClick={onCancel}
        >
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}

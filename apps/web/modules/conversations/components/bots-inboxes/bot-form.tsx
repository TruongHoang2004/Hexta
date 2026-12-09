"use client";

import { Button, Checkbox, Input } from "@hexta/ui";
import { Field, Picker } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { BotForm as BotFormValue } from "../../hooks/use-bots-inboxes-editor";
import { botInboxLimits } from "../../services/bot-inbox-forms";
import type { BotBrain, Team } from "../../services/bots-inboxes";

interface Props {
  form: BotFormValue;
  teams: Team[];
  valid: boolean;
  busy: boolean;
  onChange: (patch: Partial<BotFormValue>) => void;
  onSave: () => void;
  onCancel: () => void;
}

/** Owner form for a new or edited bot: name, brain (fixed after creation), enabled and review. */
export function BotForm({ form, teams, valid, busy, onChange, onSave, onCancel }: Props) {
  const t = useT();
  const creating = !form.id;
  return (
    <form
      aria-labelledby="bot-form"
      className="space-y-4 rounded-xl border border-border bg-surface p-5"
      onSubmit={(event) => {
        event.preventDefault();
        if (valid) onSave();
      }}
    >
      <h3 id="bot-form" className="font-semibold">
        {creating ? t("botsInboxes.bot.createTitle") : t("botsInboxes.bot.editTitle")}
      </h3>
      <Field title={t("botsInboxes.bot.name")}>
        <Input value={form.name} maxLength={botInboxLimits.name} disabled={busy} required onChange={(e) => onChange({ name: e.target.value })} />
      </Field>
      <Field title={t("botsInboxes.bot.brain")}>
        <Picker
          options={[
            { value: "ai", label: t("botsInboxes.brain.ai") },
            { value: "script", label: t("botsInboxes.brain.script") },
            { value: "team", label: t("botsInboxes.brain.team") },
          ]}
          value={form.brain}
          disabled={busy || !creating}
          onChange={(value) => onChange({ brain: (["ai", "script", "team"].includes(value) ? value : "ai") as BotBrain })}
        />
        <span className="block text-xs font-normal text-muted">{t(`botsInboxes.brainHint.${form.brain}`)}</span>
      </Field>
      {form.brain === "team" && (
        <Field title={t("botsInboxes.bot.team")}>
          <Picker
            options={teams.map((team) => ({ value: team.id, label: team.name }))}
            value={form.team_id}
            disabled={busy}
            onChange={(value) => onChange({ team_id: value })}
          />
        </Field>
      )}
      <label className="flex items-start gap-2 text-sm">
        <Checkbox checked={form.enabled} disabled={busy} onCheckedChange={(checked) => onChange({ enabled: checked === true })} />
        <span>
          {t("botsInboxes.bot.enabled")}
          <span className="block text-xs text-muted">{t("botsInboxes.bot.enabledHint")}</span>
        </span>
      </label>
      {form.brain !== "team" && (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox
            checked={form.review_required}
            disabled={busy}
            onCheckedChange={(checked) => onChange({ review_required: checked === true })}
          />
          <span>
            {t("botsInboxes.bot.review")}
            <span className="block text-xs text-muted">{t("botsInboxes.bot.reviewHint")}</span>
          </span>
        </label>
      )}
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

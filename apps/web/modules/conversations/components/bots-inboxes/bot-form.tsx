"use client";

import { Button, Checkbox, Input } from "@hexta/ui";
import { Field, Picker } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { BotForm as BotFormValue } from "../../hooks/use-bots-inboxes-editor";
import { botInboxLimits } from "../../services/bot-inbox-forms";
import type { BotBrain, Team } from "../../services/bots-inboxes";
import type { AIAnswerReadiness } from "../../services/reply-mode";

const percent = (value: number) => `${Math.round(value * 100)}%`;

interface Props {
  form: BotFormValue;
  /** The edited bot's readiness (absent for a new bot). */
  readiness?: AIAnswerReadiness;
  teams: Team[];
  valid: boolean;
  busy: boolean;
  onChange: (patch: Partial<BotFormValue>) => void;
  onSave: () => void;
  onCancel: () => void;
}

/** Owner form for a new or edited bot: name, brain (fixed after creation), enabled and review. */
export function BotForm({ form, readiness, teams, valid, busy, onChange, onSave, onCancel }: Props) {
  const t = useT();
  const creating = !form.id;
  // Per-bot AI answer opt-ins (channel routing plan B1): an AI bot that is on without review, once its own
  // staff-reviewed answers meet the bar. An opt-in already on can always be turned off.
  const autoAnswers = !creating && form.brain === "ai" && form.enabled && !form.review_required && readiness;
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
      {autoAnswers && (
        <fieldset className="space-y-2 rounded-lg border border-border p-3">
          <legend className="px-1 text-sm font-medium">{t("botsInboxes.bot.aiAnswers")}</legend>
          <p role="status" className="text-xs text-muted">
            {t("botsInboxes.bot.aiAnswersStats", {
              reviewed: readiness.reviewed,
              min: readiness.min_reviewed,
              rate: percent(readiness.accept_rate),
              minRate: percent(readiness.min_accept_rate),
              days: readiness.window_days,
            })}{" "}
            {readiness.ready ? t("botsInboxes.bot.aiAnswersReady") : t("botsInboxes.bot.aiAnswersNotReady")}
          </p>
          {(["auto_send_answers", "auto_send_written_answers"] as const).map((field) => (
            <label key={field} className="flex items-start gap-2 text-sm">
              <Checkbox
                checked={!!form[field]}
                disabled={busy || (!form[field] && !readiness.ready)}
                onCheckedChange={(checked) => onChange({ [field]: checked === true })}
              />
              <span>
                {t(field === "auto_send_answers" ? "botsInboxes.bot.autoAnswers" : "botsInboxes.bot.autoWritten")}
                <span className="block text-xs text-muted">
                  {t(field === "auto_send_answers" ? "botsInboxes.bot.autoAnswersHint" : "botsInboxes.bot.autoWrittenHint")}
                </span>
              </span>
            </label>
          ))}
        </fieldset>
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

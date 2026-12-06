"use client";

import { Checkbox, Input } from "@hexta/ui";
import { Field } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { defaultHours, type PlaybookHours } from "../../services/bot-playbooks";

// ISO weekdays (1 Monday … 7 Sunday) with their message keys.
const weekdays = [
  [1, "mon"],
  [2, "tue"],
  [3, "wed"],
  [4, "thu"],
  [5, "fri"],
  [6, "sat"],
  [7, "sun"],
] as const;

interface Props {
  hours: PlaybookHours | null;
  readOnly: boolean;
  onChange: (hours: PlaybookHours | null) => void;
}

/** The shop's opening hours, used by "outside opening hours" rules. */
export function PlaybookHoursField({ hours, readOnly, onChange }: Props) {
  const t = useT();
  return (
    <fieldset className="space-y-3">
      <legend className="text-sm font-semibold">{t("botsInboxes.playbook.hoursTitle")}</legend>
      <label className="flex items-start gap-2 text-sm">
        <Checkbox checked={hours !== null} disabled={readOnly} onCheckedChange={(checked) => onChange(checked === true ? { ...defaultHours } : null)} />
        <span>
          {t("botsInboxes.playbook.hoursEnabled")}
          <span className="block text-xs text-muted">{t("botsInboxes.playbook.hoursHint")}</span>
        </span>
      </label>
      {hours && (
        <div className="space-y-3">
          <div className="grid gap-3 sm:grid-cols-3">
            <Field title={t("botsInboxes.playbook.hoursOpen")}>
              <Input type="time" value={hours.open} readOnly={readOnly} onChange={(e) => onChange({ ...hours, open: e.target.value })} />
            </Field>
            <Field title={t("botsInboxes.playbook.hoursClose")}>
              <Input type="time" value={hours.close} readOnly={readOnly} onChange={(e) => onChange({ ...hours, close: e.target.value })} />
            </Field>
            <Field title={t("botsInboxes.playbook.timezone")}>
              <Input value={hours.timezone} maxLength={64} readOnly={readOnly} onChange={(e) => onChange({ ...hours, timezone: e.target.value.trim() })} />
            </Field>
          </div>
          <div role="group" aria-label={t("botsInboxes.playbook.days")} className="flex flex-wrap gap-3">
            {weekdays.map(([day, key]) => (
              <label key={day} className="flex items-center gap-1.5 text-sm">
                <Checkbox
                  checked={hours.days.includes(day)}
                  disabled={readOnly}
                  onCheckedChange={(checked) =>
                    onChange({ ...hours, days: checked === true ? [...hours.days, day] : hours.days.filter((d) => d !== day) })
                  }
                />
                {t(`botsInboxes.playbook.weekday.${key}`)}
              </label>
            ))}
          </div>
        </div>
      )}
    </fieldset>
  );
}

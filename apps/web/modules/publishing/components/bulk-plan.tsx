"use client";

import { Checkbox, Input } from "@hexta/ui";
import { Field } from "@/components/primitives";
import { useLocale, useT } from "@/lib/i18n/provider";
import type { SchedulePlan } from "../types";

interface Props {
  plan: SchedulePlan;
  times: string;
  onPlan: (plan: SchedulePlan) => void;
  onTimes: (times: string) => void;
}

/** When the posts without their own time go out. */
export function BulkPlan({ plan, times, onPlan, onTimes }: Props) {
  const t = useT();
  const locale = useLocale() === "vi" ? "vi-VN" : "en-US";
  // 4 January 2026 is a Sunday, day 0.
  const dayName = (day: number) => new Date(2026, 0, 4 + day).toLocaleDateString(locale, { weekday: "short" });
  return (
    <fieldset className="space-y-3 rounded-xl border border-border bg-surface p-4">
      <legend className="px-1 text-sm font-semibold">{`${t("posts.bulk.plan")} (${plan.timezone})`}</legend>
      <div className="grid gap-3 md:grid-cols-3">
        <Field title={t("posts.bulk.start")}>
          <Input type="date" value={plan.start_date} onChange={(event) => onPlan({ ...plan, start_date: event.target.value })} />
        </Field>
        <Field title={t("posts.bulk.times")}>
          <Input value={times} onChange={(event) => onTimes(event.target.value)} />
        </Field>
        <Field title={t("posts.bulk.gap")}>
          <Input type="number" min={0} max={10080} value={plan.min_gap_minutes} onChange={(event) => onPlan({ ...plan, min_gap_minutes: Number(event.target.value) })} />
        </Field>
      </div>
      <div className="flex flex-wrap items-center gap-3 text-sm" role="group" aria-label={t("posts.bulk.weekdays")}>
        {[1, 2, 3, 4, 5, 6, 0].map((day) => (
          <label key={day} className="flex items-center gap-1.5">
            <Checkbox
              checked={!plan.weekdays.length || plan.weekdays.includes(day)}
              onCheckedChange={(next) => {
                const current = plan.weekdays.length ? plan.weekdays : [0, 1, 2, 3, 4, 5, 6];
                const days = next === true ? [...current, day] : current.filter((d) => d !== day);
                onPlan({ ...plan, weekdays: days.length === 7 ? [] : days });
              }}
            />
            {dayName(day)}
          </label>
        ))}
      </div>
      <label className="flex items-center gap-2 text-sm">
        <Checkbox checked={plan.avoid_conflicts} onCheckedChange={(next) => onPlan({ ...plan, avoid_conflicts: next === true })} />
        {t("posts.bulk.avoid")}
      </label>
    </fieldset>
  );
}

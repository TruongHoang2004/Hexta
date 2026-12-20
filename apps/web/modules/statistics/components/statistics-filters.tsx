"use client";

import { Input } from "@hexta/ui";
import { Field, Picker, SegmentedFilter } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { StatsFilter, StatsOption } from "../types";
import { customRangeProblem, statsPeriods } from "../utils";

interface Props {
  filter: StatsFilter;
  connections: StatsOption[];
  bots: StatsOption[];
  onChange: (filter: StatsFilter) => void;
}

/** Period presets with a custom day range, and the channel and bot pickers. */
export function StatisticsFilters({ filter, connections, bots, onChange }: Props) {
  const t = useT();
  const periodOptions = statsPeriods.map((period) => ({ value: period, label: t(`statistics.periods.${period}`) }));
  const connectionOptions = [{ value: "", label: t("statistics.filters.allConnections") }, ...connections.map((row) => ({ value: row.id, label: row.label }))];
  const botOptions = [{ value: "", label: t("statistics.filters.allBots") }, ...bots.map((row) => ({ value: row.id, label: row.label }))];
  const problem = filter.period === "custom" ? customRangeProblem(filter.from, filter.to) : null;
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-end gap-3">
        <div className="space-y-1.5">
          <p className="text-sm font-medium">{t("statistics.filters.period")}</p>
          <SegmentedFilter label={t("statistics.filters.period")} options={periodOptions} value={filter.period} onChange={(period) => onChange({ ...filter, period })} />
        </div>
        {filter.period === "custom" && (
          <>
            <div className="w-44">
              <Field title={t("statistics.filters.from")}>
                <Input type="date" value={filter.from} max={filter.to || undefined} onChange={(event) => onChange({ ...filter, from: event.target.value })} />
              </Field>
            </div>
            <div className="w-44">
              <Field title={t("statistics.filters.to")}>
                <Input type="date" value={filter.to} min={filter.from || undefined} onChange={(event) => onChange({ ...filter, to: event.target.value })} />
              </Field>
            </div>
          </>
        )}
        <div className="w-64">
          <Field title={t("statistics.filters.connection")}>
            <Picker options={connectionOptions} value={filter.connectionID} onChange={(connectionID) => onChange({ ...filter, connectionID })} />
          </Field>
        </div>
        <div className="w-52">
          <Field title={t("statistics.filters.bot")}>
            <Picker options={botOptions} value={filter.botID} onChange={(botID) => onChange({ ...filter, botID })} />
          </Field>
        </div>
      </div>
      {problem && (
        <p role="alert" className="text-sm text-error">
          {t(`statistics.filters.problem.${problem}`)}
        </p>
      )}
    </div>
  );
}

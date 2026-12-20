"use client";

import { useState } from "react";
import { Notice, secondaryClass } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useLocale, useT } from "@/lib/i18n/provider";
import { useStatistics } from "../hooks/use-statistics";
import { useStatisticsOptions } from "../hooks/use-statistics-options";
import type { StatsFilter } from "../types";
import { StatisticsContent } from "./statistics-content";
import { StatisticsFilters } from "./statistics-filters";
import { customRangeProblem } from "../utils";

const initialFilter: StatsFilter = { period: "7d", from: "", to: "", connectionID: "", botID: "" };

/** Tenant statistics: messages, conversations and customers, AI and bots, from the hourly rollup. */
export function StatisticsScreen() {
  const { tenant } = useWorkspace();
  const t = useT();
  const locale = useLocale();
  const tenantID = tenant?.id ?? "";
  const [filter, setFilter] = useState<StatsFilter>(initialFilter);
  const view = useStatistics(tenantID, filter);
  const options = useStatisticsOptions(tenantID);
  const incomplete = filter.period === "custom" && customRangeProblem(filter.from, filter.to) !== null;
  const through = view.data?.computed_through;
  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <h1 className="text-2xl font-semibold">{t("statistics.title")}</h1>
        <button type="button" className={secondaryClass} disabled={view.loading || incomplete} onClick={view.reload}>
          {t("statistics.refresh")}
        </button>
      </div>
      <StatisticsFilters filter={filter} connections={options.connections} bots={options.bots} onChange={setFilter} />
      <p className="text-xs text-muted">{t("statistics.scopeNote")}</p>
      <Notice error={view.error || options.error} />
      {view.loading && <p role="status">{t("statistics.loading")}</p>}
      {incomplete && <p className="text-sm text-muted">{t("statistics.incomplete")}</p>}
      {view.data && !incomplete && (
        <div aria-busy={view.loading} className={view.loading ? "opacity-60" : undefined}>
          <p className="mb-4 text-xs text-muted">
            {through
              ? t("statistics.freshness", { time: new Date(through).toLocaleString(locale) })
              : t("statistics.freshnessNone")}
          </p>
          <StatisticsContent data={view.data} />
        </div>
      )}
    </div>
  );
}

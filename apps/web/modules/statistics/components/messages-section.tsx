"use client";

import { CartesianGrid, Legend, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { useT } from "@/lib/i18n/provider";
import type { Statistics } from "../types";
import { share, type ChartRow } from "../utils";
import { axisTick, chartColors, tooltipStyle } from "./chart-style";
import { ChartCard } from "./chart-card";
import { MetricTile } from "./metric-tile";

interface Props {
  data: Statistics;
  rows: ChartRow[];
  /** Customer messages belong to no bot, so they are hidden while one bot is selected. */
  hideInbound: boolean;
}

/** Message counts and their trend. */
export function MessagesSection({ data, rows, hideInbound }: Props) {
  const t = useT();
  const { current, previous } = data;
  const failedShare = share(current.failed_messages, current.outbound_messages);
  const label = t("statistics.messages.chartLabel");
  // A few buckets are drawn with points, so a single busy day is not mistaken for a ramp.
  const dots = rows.length <= 31 ? { r: 3 } : false;
  return (
    <section aria-labelledby="stats-messages" className="space-y-3">
      <h2 id="stats-messages" className="text-lg font-semibold">
        {t("statistics.messages.title")}
      </h2>
      <div className="grid gap-3 sm:grid-cols-3">
        {!hideInbound && (
          <MetricTile
            label={t("statistics.messages.inbound")}
            value={current.inbound_messages.toLocaleString()}
            compare={{ current: current.inbound_messages, previous: previous.inbound_messages }}
          />
        )}
        <MetricTile
          label={t("statistics.messages.outbound")}
          value={current.outbound_messages.toLocaleString()}
          compare={{ current: current.outbound_messages, previous: previous.outbound_messages }}
        />
        <MetricTile
          label={t("statistics.messages.failed")}
          value={current.failed_messages.toLocaleString()}
          note={failedShare === null ? undefined : t("statistics.messages.failedNote", { percent: failedShare })}
          compare={{ current: current.failed_messages, previous: previous.failed_messages }}
        />
      </div>
      <ChartCard title={label}>
        <ResponsiveContainer width="100%" height="100%">
          <LineChart data={rows} aria-label={label} role="img">
            <CartesianGrid stroke={chartColors.grid} strokeDasharray="3 3" />
            <XAxis dataKey="label" tick={axisTick} stroke={chartColors.grid} minTickGap={24} />
            <YAxis allowDecimals={false} tick={axisTick} stroke={chartColors.grid} width={40} />
            <Tooltip contentStyle={tooltipStyle} />
            <Legend />
            {!hideInbound && (
              <Line type="linear" dataKey="inbound_messages" name={t("statistics.series.inbound")} stroke={chartColors.primary} strokeWidth={2} dot={dots} />
            )}
            <Line type="linear" dataKey="outbound_messages" name={t("statistics.series.outbound")} stroke={chartColors.success} strokeWidth={2} strokeDasharray="5 3" dot={dots} />
          </LineChart>
        </ResponsiveContainer>
      </ChartCard>
    </section>
  );
}

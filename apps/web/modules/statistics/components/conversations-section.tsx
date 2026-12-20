"use client";

import { Bar, BarChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { useT } from "@/lib/i18n/provider";
import type { Statistics } from "../types";
import { durationParts, type ChartRow } from "../utils";
import { axisTick, chartColors, tooltipStyle } from "./chart-style";
import { ChartCard } from "./chart-card";
import { MetricTile } from "./metric-tile";

interface Props {
  data: Statistics;
  rows: ChartRow[];
  /** Conversation counts and customers belong to no bot, so they are hidden while one bot is selected. */
  hideUnattributed: boolean;
}

/**
 * Conversations, customers and how quickly they are first answered. Closed conversations are sessions that ended the
 * conversation (not handovers); the first reply is measured per session (EPIC-013 R4).
 */
export function ConversationsSection({ data, rows, hideUnattributed }: Props) {
  const t = useT();
  const { current, previous } = data;
  const duration = durationParts(current.first_response_avg_ms);
  const label = t("statistics.conversations.chartLabel");
  return (
    <section aria-labelledby="stats-conversations" className="space-y-3">
      <h2 id="stats-conversations" className="text-lg font-semibold">
        {t("statistics.conversations.title")}
      </h2>
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {!hideUnattributed && (
          <>
            <MetricTile
              label={t("statistics.conversations.created")}
              value={current.new_conversations.toLocaleString()}
              compare={{ current: current.new_conversations, previous: previous.new_conversations }}
            />
            <MetricTile
              label={t("statistics.conversations.closed")}
              value={current.closed_conversations.toLocaleString()}
              note={t("statistics.conversations.closedNote")}
              compare={{ current: current.closed_conversations, previous: previous.closed_conversations }}
            />
            <MetricTile
              label={t("statistics.conversations.customers")}
              value={current.active_customers.toLocaleString()}
              note={t("statistics.conversations.customersNote")}
              compare={{ current: current.active_customers, previous: previous.active_customers }}
            />
            <MetricTile
              label={t("statistics.conversations.open")}
              value={data.open_conversations.toLocaleString()}
              note={t("statistics.conversations.openNote")}
            />
          </>
        )}
        <MetricTile
          label={t("statistics.conversations.firstResponse")}
          value={current.first_response_count > 0 ? t(`statistics.duration.${duration.unit}`, { value: duration.value }) : "—"}
          note={
            current.first_response_count > 0
              ? t("statistics.conversations.firstResponseNote", { count: current.first_response_count })
              : t("statistics.conversations.firstResponseNone")
          }
        />
      </div>
      {!hideUnattributed && (
        <ChartCard title={label}>
          <ResponsiveContainer width="100%" height="100%">
            <BarChart data={rows} aria-label={label} role="img">
              <CartesianGrid stroke={chartColors.grid} strokeDasharray="3 3" />
              <XAxis dataKey="label" tick={axisTick} stroke={chartColors.grid} minTickGap={24} />
              <YAxis allowDecimals={false} tick={axisTick} stroke={chartColors.grid} width={40} />
              <Tooltip contentStyle={tooltipStyle} cursor={{ fill: "var(--border)", opacity: 0.4 }} />
              <Legend />
              <Bar dataKey="new_conversations" name={t("statistics.series.created")} fill={chartColors.primary} radius={[2, 2, 0, 0]} />
              <Bar dataKey="closed_conversations" name={t("statistics.series.closed")} fill={chartColors.warning} radius={[2, 2, 0, 0]} />
            </BarChart>
          </ResponsiveContainer>
        </ChartCard>
      )}
    </section>
  );
}

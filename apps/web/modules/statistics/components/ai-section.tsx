"use client";

import { Bar, BarChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { useT } from "@/lib/i18n/provider";
import type { Statistics } from "../types";
import { share, type ChartRow } from "../utils";
import { axisTick, chartColors, tooltipStyle } from "./chart-style";
import { ChartCard } from "./chart-card";
import { MetricTile } from "./metric-tile";

/** What the bots decided and what the AI used. Tokens are counts: no price is applied to them. */
export function AISection({ data, rows }: { data: Statistics; rows: ChartRow[] }) {
  const t = useT();
  const { current, previous } = data;
  const autoShare = share(current.ai_auto_sent, current.ai_sent);
  const reviewed = current.ai_sent - current.ai_auto_sent + current.ai_discarded;
  const discardedShare = share(current.ai_discarded, reviewed);
  const cachedShare = share(current.ai_cached_input_tokens, current.ai_input_tokens);
  const decisions = t("statistics.ai.chartDecisions");
  const tokens = t("statistics.ai.chartTokens");
  return (
    <section aria-labelledby="stats-ai" className="space-y-3">
      <h2 id="stats-ai" className="text-lg font-semibold">
        {t("statistics.ai.title")}
      </h2>
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <MetricTile
          label={t("statistics.ai.sent")}
          value={current.ai_sent.toLocaleString()}
          compare={{ current: current.ai_sent, previous: previous.ai_sent }}
        />
        <MetricTile
          label={t("statistics.ai.autoSent")}
          value={current.ai_auto_sent.toLocaleString()}
          note={autoShare === null ? undefined : t("statistics.ai.autoSentNote", { percent: autoShare })}
          compare={{ current: current.ai_auto_sent, previous: previous.ai_auto_sent }}
        />
        <MetricTile
          label={t("statistics.ai.handoffs")}
          value={current.handoffs.toLocaleString()}
          note={t("statistics.ai.handoffsNote")}
          compare={{ current: current.handoffs, previous: previous.handoffs }}
        />
        <MetricTile
          label={t("statistics.ai.discardedRate")}
          value={discardedShare === null ? "—" : `${discardedShare}%`}
          note={discardedShare === null ? undefined : t("statistics.ai.discardedNote", { discarded: current.ai_discarded, reviewed })}
        />
        <MetricTile label={t("statistics.ai.errors")} value={current.ai_errors.toLocaleString()} compare={{ current: current.ai_errors, previous: previous.ai_errors }} />
        <MetricTile
          label={t("statistics.ai.held")}
          value={current.ai_held.toLocaleString()}
          note={t("statistics.ai.heldNote")}
          compare={{ current: current.ai_held, previous: previous.ai_held }}
        />
        <MetricTile
          label={t("statistics.ai.inputTokens")}
          value={current.ai_input_tokens.toLocaleString()}
          note={cachedShare === null ? undefined : t("statistics.ai.inputTokensNote", { percent: cachedShare })}
          compare={{ current: current.ai_input_tokens, previous: previous.ai_input_tokens }}
        />
        <MetricTile
          label={t("statistics.ai.outputTokens")}
          value={current.ai_output_tokens.toLocaleString()}
          note={t("statistics.ai.tokensNote")}
          compare={{ current: current.ai_output_tokens, previous: previous.ai_output_tokens }}
        />
      </div>
      <div className="grid gap-3 lg:grid-cols-2">
        <ChartCard title={decisions}>
          <ResponsiveContainer width="100%" height="100%">
            <BarChart data={rows} aria-label={decisions} role="img">
              <CartesianGrid stroke={chartColors.grid} strokeDasharray="3 3" />
              <XAxis dataKey="label" tick={axisTick} stroke={chartColors.grid} minTickGap={24} />
              <YAxis allowDecimals={false} tick={axisTick} stroke={chartColors.grid} width={40} />
              <Tooltip contentStyle={tooltipStyle} cursor={{ fill: "var(--border)", opacity: 0.4 }} />
              <Legend />
              <Bar dataKey="ai_sent" stackId="decisions" name={t("statistics.ai.series.sent")} fill={chartColors.success} />
              <Bar dataKey="handoffs" stackId="decisions" name={t("statistics.ai.series.handoffs")} fill={chartColors.warning} />
              <Bar dataKey="ai_discarded" stackId="decisions" name={t("statistics.ai.series.discarded")} fill={chartColors.error} />
            </BarChart>
          </ResponsiveContainer>
        </ChartCard>
        <ChartCard title={tokens}>
          <ResponsiveContainer width="100%" height="100%">
            <BarChart data={rows} aria-label={tokens} role="img">
              <CartesianGrid stroke={chartColors.grid} strokeDasharray="3 3" />
              <XAxis dataKey="label" tick={axisTick} stroke={chartColors.grid} minTickGap={24} />
              <YAxis allowDecimals={false} tick={axisTick} stroke={chartColors.grid} width={56} />
              <Tooltip contentStyle={tooltipStyle} cursor={{ fill: "var(--border)", opacity: 0.4 }} />
              <Legend />
              <Bar dataKey="ai_cached_input_tokens" stackId="tokens" name={t("statistics.ai.series.cachedInput")} fill={chartColors.muted} />
              <Bar dataKey="uncached_input_tokens" stackId="tokens" name={t("statistics.ai.series.freshInput")} fill={chartColors.primary} />
              <Bar dataKey="ai_output_tokens" stackId="tokens" name={t("statistics.ai.series.output")} fill={chartColors.success} />
            </BarChart>
          </ResponsiveContainer>
        </ChartCard>
      </div>
    </section>
  );
}

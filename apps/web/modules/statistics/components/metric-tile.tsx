"use client";

import { useT } from "@/lib/i18n/provider";
import { percentChange } from "../utils";

interface Props {
  label: string;
  value: string;
  /** A clarifying line under the value. */
  note?: string;
  /** Current and previous figures; when given the tile says how the figure moved. Omit for live or ratio tiles. */
  compare?: { current: number; previous: number };
}

/** One headline figure with its label, an optional note and the change against the previous period. */
export function MetricTile({ label, value, note, compare }: Props) {
  const t = useT();
  const change = compare ? percentChange(compare.current, compare.previous) : undefined;
  let movement = "";
  if (change === null) movement = t("statistics.compare.none");
  else if (change === 0) movement = t("statistics.compare.same");
  else if (change !== undefined) movement = t(change > 0 ? "statistics.compare.up" : "statistics.compare.down", { percent: Math.abs(change) });
  return (
    <div className="rounded-xl border border-border bg-surface p-4">
      <p className="text-xs text-muted">{label}</p>
      <p className="mt-1 text-2xl font-semibold tabular-nums">{value}</p>
      {note && <p className="mt-1 text-xs text-muted">{note}</p>}
      {movement && <p className="mt-1 text-xs text-muted">{movement}</p>}
    </div>
  );
}

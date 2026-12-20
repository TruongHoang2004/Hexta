import type { StatsFilter, StatsGranularity, StatsPoint, StatsTotals } from "./types";

export const statsPeriods = ["today", "7d", "30d", "custom"] as const;

/** The API refuses longer intervals. */
export const maxRangeDays = 93;

const periodDays = { today: 1, "7d": 7, "30d": 30 } as const;

/** YYYY-MM-DD of a date in the browser's local time zone, the value of an `<input type="date">`. */
export function localDate(value: Date): string {
  const month = String(value.getMonth() + 1).padStart(2, "0");
  const day = String(value.getDate()).padStart(2, "0");
  return `${value.getFullYear()}-${month}-${day}`;
}

function parseLocalDate(value: string): Date | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (!match) return null;
  const parsed = new Date(Number(match[1]), Number(match[2]) - 1, Number(match[3]));
  return localDate(parsed) === value ? parsed : null;
}

export type CustomRangeProblem = "missing" | "reversed" | "tooLong";

/** Why a custom range cannot be read, or null when it can. Both days are inclusive. */
export function customRangeProblem(from: string, to: string): CustomRangeProblem | null {
  const start = parseLocalDate(from);
  const end = parseLocalDate(to);
  if (!start || !end) return "missing";
  if (start.getTime() > end.getTime()) return "reversed";
  const days = Math.round((new Date(end.getFullYear(), end.getMonth(), end.getDate() + 1).getTime() - start.getTime()) / 86400000);
  return days > maxRangeDays ? "tooLong" : null;
}

/**
 * Half-open [from, to) instants for the filter, in the browser's local time zone: whole local days, ending with today
 * for the presets. Null while a custom range is incomplete or invalid.
 */
export function statsRange(filter: StatsFilter, now: Date): { from: string; to: string } | null {
  if (filter.period === "custom") {
    if (customRangeProblem(filter.from, filter.to)) return null;
    const start = parseLocalDate(filter.from) as Date;
    const end = parseLocalDate(filter.to) as Date;
    return { from: start.toISOString(), to: new Date(end.getFullYear(), end.getMonth(), end.getDate() + 1).toISOString() };
  }
  const to = new Date(now.getFullYear(), now.getMonth(), now.getDate() + 1);
  const from = new Date(to.getFullYear(), to.getMonth(), to.getDate() - periodDays[filter.period]);
  return { from: from.toISOString(), to: to.toISOString() };
}

/** The browser's IANA time zone, which cuts the API's day buckets; UTC where it cannot be read. */
export function browserTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC";
  } catch {
    return "UTC";
  }
}

/** Percent change from `previous` to `current`, rounded; null when there is nothing to compare with. */
export function percentChange(current: number, previous: number): number | null {
  if (previous === 0) return current === 0 ? 0 : null;
  return Math.round(((current - previous) / previous) * 100);
}

/** Share of `part` in `whole` as a percentage with one decimal; null when `whole` is 0. */
export function share(part: number, whole: number): number | null {
  if (whole <= 0) return null;
  return Math.round((part / whole) * 1000) / 10;
}

/** A duration in the largest sensible unit: seconds below a minute, minutes below an hour, else hours (one decimal). */
export function durationParts(ms: number): { unit: "seconds" | "minutes" | "hours"; value: number } {
  if (ms < 60_000) return { unit: "seconds", value: Math.max(0, Math.round(ms / 1000)) };
  if (ms < 3_600_000) return { unit: "minutes", value: Math.round(ms / 60_000) };
  return { unit: "hours", value: Math.round(ms / 360_000) / 10 };
}

/** One chart row: the bucket's label on the axis plus its figures. */
export interface ChartRow extends StatsTotals {
  bucket: string;
  label: string;
  /** Input tokens not served from the cache. */
  uncached_input_tokens: number;
}

/** Axis labels in the request's time zone: "HH:00" within one day, "DD/MM HH:00" across days, "DD/MM" for day buckets. */
export function chartRows(points: StatsPoint[], granularity: StatsGranularity, timeZone: string, locale: string): ChartRow[] {
  const zone = { timeZone };
  const day = new Intl.DateTimeFormat(locale, { ...zone, day: "2-digit", month: "2-digit" });
  const hour = new Intl.DateTimeFormat(locale, { ...zone, hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
  const first = points.length ? day.format(new Date(points[0].bucket)) : "";
  const oneDay = points.every((point) => day.format(new Date(point.bucket)) === first);
  return points.map((point) => {
    const at = new Date(point.bucket);
    const label = granularity === "day" ? day.format(at) : oneDay ? hour.format(at) : `${day.format(at)} ${hour.format(at)}`;
    return { ...point, label, uncached_input_tokens: Math.max(0, point.ai_input_tokens - point.ai_cached_input_tokens) };
  });
}

/** True when nothing at all happened in the interval (and the interval before it). */
export function isQuiet(current: StatsTotals, previous: StatsTotals): boolean {
  const sum = (totals: StatsTotals) =>
    totals.inbound_messages + totals.outbound_messages + totals.new_conversations + totals.closed_conversations + totals.handoffs + totals.ai_sent;
  return sum(current) === 0 && sum(previous) === 0;
}

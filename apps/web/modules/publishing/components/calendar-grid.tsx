"use client";

import { Plus } from "lucide-react";
import { useLocale, useT } from "@/lib/i18n/provider";
import type { ChannelAccess, Post } from "../types";
import { dayKey, suggestedTime } from "../utils";
import { CalendarEntry } from "./calendar-entry";

interface Props {
  days: Date[];
  month: number;
  posts: Post[];
  channels: ChannelAccess[];
  selected: string;
  onSelect: (id: string) => void;
  onCompose: (at: Date) => void;
}

/** A month of posts. Narrow screens show only the days of the month that have posts or can take one. */
export function CalendarGrid({ days, month, posts, channels, selected, onSelect, onCompose }: Props) {
  const t = useT();
  const locale = useLocale() === "vi" ? "vi-VN" : "en-US";
  const now = new Date();
  const writable = channels.some((c) => c.can_create);
  const byDay = new Map<string, Post[]>();
  for (const post of [...posts].reverse()) {
    if (!post.scheduled_at || post.status === "cancelled") continue;
    const key = dayKey(new Date(post.scheduled_at));
    byDay.set(key, [...(byDay.get(key) ?? []), post]);
  }
  return (
    <div className="overflow-hidden rounded-xl border border-border bg-surface">
      <div aria-hidden className="hidden grid-cols-7 border-b border-border text-xs text-muted md:grid">
        {days.slice(0, 7).map((day) => (
          <span key={day.getDay()} className="px-2 py-1">
            {day.toLocaleDateString(locale, { weekday: "short" })}
          </span>
        ))}
      </div>
      <ul className="grid grid-cols-1 md:grid-cols-7">
        {days.map((day) => {
          const key = dayKey(day);
          const rows = byDay.get(key) ?? [];
          const at = writable ? suggestedTime(day, now) : null;
          const outside = day.getMonth() !== month;
          return (
            <li
              key={key}
              className={`min-h-24 min-w-0 space-y-1 border-b border-border p-2 md:border-r ${outside ? "hidden bg-background md:block" : rows.length ? "" : "max-md:min-h-0"}`}
            >
              <div className="flex items-center justify-between gap-1">
                <time
                  dateTime={key}
                  className={`text-xs ${key === dayKey(now) ? "rounded-full bg-primary px-1.5 py-0.5 text-primary-foreground" : outside ? "text-muted" : "font-medium"}`}
                >
                  <span className="md:hidden">{day.toLocaleDateString(locale, { weekday: "short", day: "numeric" })}</span>
                  <span className="hidden md:inline">{day.getDate()}</span>
                </time>
                {at && (
                  <button
                    type="button"
                    className="rounded p-1 text-muted hover:bg-background hover:text-foreground"
                    aria-label={t("posts.calendar.add", { day: day.toLocaleDateString(locale, { dateStyle: "long" }) })}
                    onClick={() => onCompose(at)}
                  >
                    <Plus aria-hidden className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>
              {rows.map((post) => (
                <CalendarEntry
                  key={post.id}
                  post={post}
                  channel={channels.find((c) => c.channel_id === post.channel_id)?.name ?? ""}
                  locale={locale}
                  selected={post.id === selected}
                  onSelect={() => onSelect(post.id)}
                />
              ))}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

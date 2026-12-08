"use client";

import { useLocale, useT } from "@/lib/i18n/provider";
import type { BulkDraft, PlannedTime } from "../types";

/** What goes out when, before anything is saved. */
export function BulkPreview({ times, items }: { times: PlannedTime[]; items: BulkDraft[] }) {
  const t = useT();
  const locale = useLocale() === "vi" ? "vi-VN" : "en-US";
  return (
    <section className="rounded-xl border border-border bg-surface p-4" aria-label={t("posts.bulk.previewTitle")}>
      <h2 className="mb-2 font-semibold">{t("posts.bulk.previewTitle")}</h2>
      <ol className="divide-y divide-border text-sm">
        {times.map((time) => (
          <li key={time.index} className="flex flex-wrap items-center justify-between gap-2 py-2">
            <span className="min-w-0 flex-1 truncate">{items[time.index]?.content || items[time.index]?.link_url || t("posts.bulk.item", { number: time.index + 1 })}</span>
            <time className="font-medium">{new Date(time.scheduled_at).toLocaleString(locale, { dateStyle: "medium", timeStyle: "short" })}</time>
            {(time.explicit || time.note) && (
              <span className="text-xs text-muted">
                {time.note === "past_time" ? t("posts.bulk.past") : time.note ? t("posts.bulk.skipped", { count: time.skipped ?? 0 }) : t("posts.bulk.explicit")}
              </span>
            )}
          </li>
        ))}
      </ol>
    </section>
  );
}

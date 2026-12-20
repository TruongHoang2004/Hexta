"use client";

import { useMemo } from "react";
import { EmptyState } from "@/components/primitives";
import { useLocale, useT } from "@/lib/i18n/provider";
import type { Statistics } from "../types";
import { chartRows, isQuiet } from "../utils";
import { AISection } from "./ai-section";
import { ConversationsSection } from "./conversations-section";
import { MessagesSection } from "./messages-section";

/** Loaded statistics: a note when nothing happened, otherwise messages, conversations and AI sections. */
export function StatisticsContent({ data }: { data: Statistics }) {
  const t = useT();
  const locale = useLocale();
  const { granularity, timezone } = data.filters;
  const rows = useMemo(() => chartRows(data.series, granularity, timezone, locale), [data.series, granularity, timezone, locale]);
  if (isQuiet(data.current, data.previous)) {
    return <EmptyState title={t("statistics.empty.title")} description={t("statistics.empty.body")} />;
  }
  return (
    <div className="space-y-8">
      {data.bot_scoped && <p className="rounded-lg border border-border bg-surface p-3 text-sm text-muted">{t("statistics.botScoped")}</p>}
      <MessagesSection data={data} rows={rows} hideInbound={data.bot_scoped} />
      <ConversationsSection data={data} rows={rows} hideUnattributed={data.bot_scoped} />
      <AISection data={data} rows={rows} />
    </div>
  );
}

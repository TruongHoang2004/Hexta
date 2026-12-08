"use client";

import { useState } from "react";
import { secondaryClass } from "@/components/primitives";
import { useLocale, useT } from "@/lib/i18n/provider";
import { monthGrid } from "../utils";
import { CalendarGrid } from "./calendar-grid";
import { PostWorkspace } from "./post-workspace";

/** Posts by day, in the browser's time zone. */
export function CalendarScreen() {
  const t = useT();
  const locale = useLocale() === "vi" ? "vi-VN" : "en-US";
  const [month, setMonth] = useState(() => new Date(new Date().getFullYear(), new Date().getMonth(), 1));
  const [selected, setSelected] = useState("");
  const days = monthGrid(month.getFullYear(), month.getMonth());
  const last = days[days.length - 1];
  const query = {
    from: days[0].toISOString(),
    to: new Date(last.getFullYear(), last.getMonth(), last.getDate() + 1).toISOString(),
  };
  const move = (by: number) => {
    setSelected("");
    setMonth(new Date(month.getFullYear(), month.getMonth() + by, 1));
  };
  return (
    <PostWorkspace
      title={t("posts.calendar.title")}
      query={query}
      toolbar={
        <div className="flex flex-wrap items-center gap-2">
          <button type="button" className={secondaryClass} onClick={() => move(-1)}>
            {t("common.previous")}
          </button>
          <h2 className="min-w-40 text-center font-semibold capitalize" aria-live="polite">
            {month.toLocaleDateString(locale, { month: "long", year: "numeric" })}
          </h2>
          <button type="button" className={secondaryClass} onClick={() => move(1)}>
            {t("common.next")}
          </button>
          <span className="text-xs text-muted">{Intl.DateTimeFormat().resolvedOptions().timeZone}</span>
        </div>
      }
    >
      {({ posts, channels, card, compose }) => {
        const post = posts.find((p) => p.id === selected);
        return (
          <>
            <CalendarGrid
              days={days}
              month={month.getMonth()}
              posts={posts}
              channels={channels}
              selected={selected}
              onSelect={setSelected}
              onCompose={compose}
            />
            {post && <div aria-live="polite">{card(post)}</div>}
          </>
        );
      }}
    </PostWorkspace>
  );
}

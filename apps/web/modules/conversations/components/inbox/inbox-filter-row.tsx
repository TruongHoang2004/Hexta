"use client";

import { Check } from "lucide-react";

const rowClass = "flex min-h-9 w-full items-center gap-2 rounded-md px-2 text-left text-sm hover:bg-background";

/** One pickable row of the list filter menu: a check mark on the selected one, an optional count at the end. */
export function InboxFilterRow({ label, selected, count, onPick }: { label: string; selected: boolean; count?: number | null; onPick: () => void }) {
  return (
    <li>
      <button type="button" aria-pressed={selected} onClick={onPick} className={`${rowClass} ${selected ? "font-semibold text-primary" : ""}`}>
        <Check aria-hidden className={`size-4 shrink-0 ${selected ? "" : "invisible"}`} />
        <span className="min-w-0 flex-1 truncate">{label}</span>
        {!!count && <span className="shrink-0 text-xs text-muted">{count}</span>}
      </button>
    </li>
  );
}

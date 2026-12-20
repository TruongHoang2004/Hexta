"use client";

import { useState } from "react";
import { Check, ChevronDown } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger } from "@hexta/ui";
import { useT } from "@/lib/i18n/provider";
import type { DeskFilter } from "../../types";

export interface DeskFilterOption {
  value: DeskFilter;
  label: string;
  /** Shown at the end of the row when known. */
  count?: number | null;
}

/**
 * The list filter as the heading of the conversation list: the current view's name opens the other views, so the
 * filters take no row of their own.
 */
export function InboxFilterMenu({
  options,
  value,
  onChange,
}: {
  options: DeskFilterOption[];
  value: DeskFilter;
  onChange: (value: DeskFilter) => void;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const current = options.find((option) => option.value === value) ?? options[0];
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        aria-label={`${t("desk.filterLabel")}: ${current.label}`}
        className="-ml-2 flex min-h-9 min-w-0 items-center gap-1 rounded-lg px-2 text-base font-semibold hover:bg-background"
      >
        <span className="truncate">{current.label}</span>
        <ChevronDown aria-hidden className={`size-4 shrink-0 text-muted transition-transform ${open ? "rotate-180" : ""}`} />
      </PopoverTrigger>
      <PopoverContent align="start" className="w-60 p-1">
        <ul aria-label={t("desk.filterLabel")} className="flex flex-col">
          {options.map((option) => {
            const selected = option.value === value;
            return (
              <li key={option.value}>
                <button
                  type="button"
                  aria-pressed={selected}
                  onClick={() => {
                    onChange(option.value);
                    setOpen(false);
                  }}
                  className={`flex min-h-9 w-full items-center gap-2 rounded-md px-2 text-left text-sm hover:bg-background ${selected ? "font-semibold text-primary" : ""}`}
                >
                  <Check aria-hidden className={`size-4 shrink-0 ${selected ? "" : "invisible"}`} />
                  <span className="min-w-0 flex-1 truncate">{option.label}</span>
                  {!!option.count && <span className="shrink-0 text-xs text-muted">{option.count}</span>}
                </button>
              </li>
            );
          })}
        </ul>
      </PopoverContent>
    </Popover>
  );
}

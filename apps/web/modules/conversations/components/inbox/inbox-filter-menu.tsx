"use client";

import { useState } from "react";
import { ChevronDown } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger } from "@hexta/ui";
import { useT } from "@/lib/i18n/provider";
import type { DeskFilter } from "../../types";
import { InboxFilterRow as MenuRow } from "./inbox-filter-row";

export interface DeskFilterOption {
  value: DeskFilter;
  label: string;
  /** Shown at the end of the row when known. */
  count?: number | null;
}

/**
 * The list filter as the heading of the conversation list: the current view's name (and agent, when one is picked)
 * opens the other views and, with more than one agent, the agents, so the filters take no row of their own.
 */
export function InboxFilterMenu({
  options,
  value,
  onChange,
  agents,
  agentID,
  onAgentChange,
}: {
  options: DeskFilterOption[];
  value: DeskFilter;
  onChange: (value: DeskFilter) => void;
  /** The tenant's agents; "" in `agentID` is every agent. */
  agents: { value: string; label: string }[];
  agentID: string;
  onAgentChange: (agentID: string) => void;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const current = options.find((option) => option.value === value) ?? options[0];
  const agent = agents.find((option) => option.value === agentID);
  const label = agent ? `${current.label} · ${agent.label}` : current.label;
  const pick = (action: () => void) => () => {
    action();
    setOpen(false);
  };
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        aria-label={`${t("desk.filterLabel")}: ${label}`}
        className="-ml-2 flex min-h-9 min-w-0 items-center gap-1 rounded-lg px-2 text-base font-semibold hover:bg-background"
      >
        <span className="truncate">{label}</span>
        <ChevronDown aria-hidden className={`size-4 shrink-0 text-muted transition-transform ${open ? "rotate-180" : ""}`} />
      </PopoverTrigger>
      <PopoverContent align="start" className="max-h-[70dvh] w-64 overflow-y-auto p-1">
        <ul aria-label={t("desk.filterLabel")} className="flex flex-col">
          {options.map((option) => (
            <MenuRow
              key={option.value}
              label={option.label}
              count={option.count}
              selected={option.value === value}
              onPick={pick(() => onChange(option.value))}
            />
          ))}
        </ul>
        {(agents.length > 1 || agent) && (
          <>
            <p id="desk-agent-filter" className="mt-1 border-t border-border px-2 pt-2 pb-1 text-xs font-medium text-muted">
              {t("desk.agentFilter.label")}
            </p>
            <ul aria-labelledby="desk-agent-filter" className="flex flex-col">
              <MenuRow label={t("desk.agentFilter.all")} selected={!agentID} onPick={pick(() => onAgentChange(""))} />
              {agents.map((option) => (
                <MenuRow
                  key={option.value}
                  label={option.label}
                  selected={option.value === agentID}
                  onPick={pick(() => onAgentChange(option.value))}
                />
              ))}
            </ul>
          </>
        )}
      </PopoverContent>
    </Popover>
  );
}

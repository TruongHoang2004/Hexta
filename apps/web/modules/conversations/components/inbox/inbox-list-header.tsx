"use client";

import { ArrowUpDown, RefreshCw } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger, buttonVariants, cn } from "@hexta/ui";
import { SegmentedFilter } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { InboxSort } from "../../services/messaging";
import type { DeskFilter } from "../../types";
import { InboxFilterMenu, type DeskFilterOption } from "./inbox-filter-menu";
import { WaitingStaffButton } from "./waiting-staff-button";

const iconClass = buttonVariants({ variant: "ghost", size: "icon", className: "size-8 shrink-0 rounded-full" });

/**
 * One-line header on top of the conversation list: the current view and agent (which open the others) with the
 * live-update dot, the waiting-for-staff bell, sorting and refresh. Replaces the page title row and the filter chips.
 */
export function InboxListHeader({
  filters,
  filter,
  onFilterChange,
  agents,
  agentID,
  onAgentChange,
  live,
  waitingCount,
  waitingActive,
  onOpenWaiting,
  sort,
  onSortChange,
  loading,
  onRefresh,
}: {
  filters: DeskFilterOption[];
  filter: DeskFilter;
  onFilterChange: (filter: DeskFilter) => void;
  /** The tenant's agents to narrow the list to one; "" is every agent. */
  agents: { value: string; label: string }[];
  agentID: string;
  onAgentChange: (agentID: string) => void;
  live: boolean;
  waitingCount: number | null;
  waitingActive: boolean;
  onOpenWaiting: () => void;
  sort: InboxSort;
  onSortChange: (sort: InboxSort) => void;
  loading: boolean;
  onRefresh: () => void;
}) {
  const t = useT();
  const sorts: { value: InboxSort; label: string }[] = [
    { value: "priority", label: t("desk.sort.priority") },
    { value: "newest", label: t("desk.sort.newest") },
  ];
  const liveLabel = live ? t("desk.liveOn") : t("desk.liveOff");
  return (
    <header className="flex min-h-14 shrink-0 items-center gap-1 border-b border-border px-3">
      <h1 className="sr-only">{t("desk.title")}</h1>
      <InboxFilterMenu
        options={filters}
        value={filter}
        onChange={onFilterChange}
        agents={agents}
        agentID={agentID}
        onAgentChange={onAgentChange}
      />
      <span role="status" title={liveLabel} className="ml-1 flex shrink-0 items-center">
        <span aria-hidden className={`size-2 rounded-full ${live ? "bg-success" : "animate-pulse bg-warning"}`} />
        <span className="sr-only">{liveLabel}</span>
      </span>
      <span className="flex-1" />
      <WaitingStaffButton count={waitingCount} active={waitingActive} onOpen={onOpenWaiting} />
      <Popover>
        <PopoverTrigger className={iconClass} aria-label={t("desk.sortLabel")} title={t("desk.sortLabel")}>
          <ArrowUpDown aria-hidden className="size-4" />
        </PopoverTrigger>
        <PopoverContent align="end" className="p-2">
          <SegmentedFilter label={t("desk.sortLabel")} options={sorts} value={sort} onChange={onSortChange} size="sm" />
        </PopoverContent>
      </Popover>
      <button
        type="button"
        className={iconClass}
        disabled={loading}
        onClick={onRefresh}
        aria-label={t("desk.refresh")}
        title={t("desk.refresh")}
      >
        <RefreshCw aria-hidden className={cn("size-4", loading && "animate-spin")} />
      </button>
    </header>
  );
}

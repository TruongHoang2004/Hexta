"use client";

import Link from "next/link";
import type { TenantMember } from "@hexta/sdk";
import { EmptyState, secondaryClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { useMemberName } from "@/lib/members";
import type { useInboxConversations } from "../../hooks/use-inbox-conversations";
import type { DeskDirectory } from "../../services/desk-actions";
import type { MessagingSummary } from "../../services/messaging";
import { ConversationListItem } from "./conversation-list-item";
import type { DeskFilterOption } from "./inbox-filter-menu";
import { InboxListHeader } from "./inbox-list-header";

/** Filterable, paged list of conversations on the left of the desk, under its one-line header. */
export function ConversationList({
  tenantID,
  owner,
  members,
  directory,
  list,
  summary,
  live,
  onOpenWaiting,
  onRefresh,
  error,
  selected,
  onSelect,
  className = "flex",
}: {
  tenantID: string;
  owner: boolean;
  members: TenantMember[];
  /** Agents (names on rows, the agent filter) and teams; null until loaded. */
  directory: DeskDirectory | null;
  list: ReturnType<typeof useInboxConversations>;
  /** Tenant-wide waiting and review counts; null while unknown. */
  summary: MessagingSummary | null;
  /** The live update stream is connected. */
  live: boolean;
  onOpenWaiting: () => void;
  onRefresh: () => void;
  error: string;
  selected: string;
  onSelect: (threadID: string) => void;
  /** Display classes; the desk hides the list on small screens while a conversation is open. */
  className?: string;
}) {
  const t = useT();
  const memberName = useMemberName(members);
  const waitingCount = summary?.waiting_staff_count ?? null;
  const filters: DeskFilterOption[] = [
    { value: "all", label: t("desk.filters.all") },
    { value: "mine", label: t("desk.filters.mine") },
    { value: "waiting", label: t("desk.filters.waiting"), count: waitingCount },
    { value: "review", label: t("desk.filters.review"), count: summary?.review_pending_count ?? null },
    { value: "bot", label: t("desk.filters.bot") },
  ];
  const agents = Object.values(directory?.agents ?? {})
    .map((agent) => ({ value: agent.id, label: agent.name }))
    .sort((a, b) => a.label.localeCompare(b.label));
  return (
    <section
      className={`${className} min-h-dvh min-w-0 flex-1 flex-col border-border bg-surface lg:h-full lg:min-h-0 lg:w-80 lg:flex-none lg:border-r`}
      aria-label={t("desk.listLabel")}
    >
      <InboxListHeader
        filters={filters}
        filter={list.filter}
        onFilterChange={list.setFilter}
        agents={agents}
        agentID={list.agentID}
        onAgentChange={list.setAgent}
        live={live}
        waitingCount={waitingCount}
        waitingActive={list.filter === "waiting"}
        onOpenWaiting={onOpenWaiting}
        sort={list.sort}
        onSortChange={list.setSort}
        loading={list.loading}
        onRefresh={onRefresh}
      />
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto">
        {error && (
          <p role="alert" className="px-3 pt-2 text-sm text-error">
            {error}
          </p>
        )}
        {list.loading ? (
          <p role="status" className="px-3 py-2 text-sm text-muted">
            {t("desk.loadingList")}
          </p>
        ) : list.rows.length ? (
          <ul className="divide-y divide-border">
            {list.rows.map((row) => (
              <ConversationListItem
                key={row.thread.id}
                row={row}
                active={selected === row.thread.id}
                agentName={directory?.agents[row.thread.agent_id]?.name ?? ""}
                handlerName={row.thread.state === "member" ? memberName(row.turn?.handler_member_id) : ""}
                onSelect={() => onSelect(row.thread.id)}
              />
            ))}
          </ul>
        ) : (
          <EmptyState
            title={t("desk.emptyTitle")}
            description={t("desk.emptyBody")}
            action={
              owner ? (
                <Link href={`/tenants/${tenantID}/settings/channels`} className={secondaryClass}>
                  {t("desk.connectChannels")}
                </Link>
              ) : undefined
            }
          />
        )}
        {(list.hasPrevious || list.hasNext) && (
          <div className="flex gap-2 px-3 pb-3">
            {list.hasPrevious && (
              <button type="button" className={secondaryClass} onClick={list.firstPage}>
                {t("desk.firstPage")}
              </button>
            )}
            {list.hasNext && (
              <button type="button" className={secondaryClass} onClick={list.nextPage}>
                {t("desk.nextPage")}
              </button>
            )}
          </div>
        )}
      </div>
    </section>
  );
}

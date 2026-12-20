"use client";

import { StatusChip } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { useAuthStore } from "@/store/useAuthStore";
import type { Conversation } from "../../services/messaging";
import { lastActivity, stateChip } from "../../utils";
import { CustomerAvatar } from "./customer-avatar";

/**
 * A row in the conversation list: customer name with a channel badge, state, the conversation's agent and the member
 * handling it, and last activity. A customer whose channel changed agent has one row per agent.
 */
export function ConversationListItem({
  row,
  active,
  agentName,
  handlerName,
  onSelect,
}: {
  row: Conversation;
  active: boolean;
  /** The conversation's agent; "" while the agents are not loaded. */
  agentName: string;
  /** The member handling the conversation; "" unless a member handles it. */
  handlerName: string;
  onSelect: () => void;
}) {
  const t = useT();
  const userID = useAuthStore((state) => state.user?.id);
  const state = stateChip(t, row, userID);
  const reviewPending = row.thread.state === "bot" && !!row.turn?.review_pending;
  const who = [agentName, handlerName].filter(Boolean).join(" · ");
  return (
    <li>
      <button
        type="button"
        aria-current={active ? "true" : undefined}
        className={`flex w-full flex-col gap-1 px-3 py-2.5 text-left hover:bg-background ${active ? "bg-primary/10 shadow-[inset_3px_0_0_var(--primary)]" : ""}`}
        onClick={onSelect}
      >
        <span className="flex items-start gap-3">
          <CustomerAvatar name={row.thread.display_name} avatarURL={row.thread.avatar_url} source={row.source} />
          <span className="flex min-w-0 flex-1 flex-col gap-1">
            <span className="flex items-center justify-between gap-2">
              <span className="truncate font-semibold">{row.thread.display_name}</span>
              <span className="shrink-0 text-xs text-muted">
                {new Date(lastActivity(row)).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}
              </span>
            </span>
            <span className="flex flex-wrap items-center gap-1.5">
              <StatusChip tone={state.tone}>{state.label}</StatusChip>
              {reviewPending && <StatusChip tone="warning">{t("desk.reviewPending")}</StatusChip>}
              {row.turn?.customer_intent && (
                <StatusChip tone="neutral">{t(`desk.intent.${row.turn.customer_intent}`)}</StatusChip>
              )}
            </span>
            {who && <span className="truncate text-xs text-muted">{who}</span>}
          </span>
        </span>
      </button>
    </li>
  );
}

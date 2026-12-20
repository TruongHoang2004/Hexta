"use client";

import { ArrowLeft, Info, MoreVertical } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger, buttonVariants, cn } from "@hexta/ui";
import { StatusChip } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { useAuthStore } from "@/store/useAuthStore";
import type { DeskAccess } from "../../services/desk-actions";
import type { MessagingDetail } from "../../services/messaging";
import { stateChip } from "../../utils";
import { CustomerAvatar } from "./customer-avatar";

const iconClass = buttonVariants({ variant: "ghost", size: "icon", className: "shrink-0 rounded-full" });
const menuItemClass =
  "flex w-full items-center rounded-md px-3 py-2 text-left text-sm hover:bg-background disabled:pointer-events-none disabled:opacity-50";

/**
 * One-line conversation header: back (small screens), the customer with the channel badge, the conversation's state
 * and agent, and the actions of the current state (design 4.2) in a "more" menu: take a waiting conversation, take
 * it over from the bot, release it to the team, return it to the bot, close the session, refresh. While replies are
 * locked the reply bar also carries the take button. On small screens an info button toggles the customer panel.
 */
export function ThreadHeader({
  detail,
  access,
  handlerName,
  disabled,
  loading,
  infoOpen,
  onBack,
  onToggleInfo,
  onTake,
  onRelease,
  onReturnToBot,
  onClose,
  onRefresh,
}: {
  detail: MessagingDetail | null;
  access: DeskAccess;
  /** The member handling the conversation, when it is not the viewer. */
  handlerName: string;
  /** Busy, or a send is uncertain: actions could act on stale state. */
  disabled: boolean;
  loading: boolean;
  infoOpen: boolean;
  onBack: () => void;
  onToggleInfo: () => void;
  onTake: () => void;
  onRelease: () => void;
  onReturnToBot: () => void;
  onClose: () => void;
  onRefresh: () => void;
}) {
  const t = useT();
  const userID = useAuthStore((state) => state.user?.id);
  const conversation = detail?.conversation;
  const turn = conversation?.turn;
  const state = stateChip(t, conversation, userID, handlerName);
  const name = conversation?.thread.display_name ?? t("desk.conversation");
  const reviewPending = conversation?.thread.state === "bot" && !!turn?.review_pending;
  return (
    <header className="flex min-h-14 shrink-0 items-center gap-2 border-b border-border px-2 py-1.5 sm:px-3">
      <button type="button" className={cn(iconClass, "lg:hidden")} aria-label={t("desk.back")} onClick={onBack}>
        <ArrowLeft aria-hidden="true" className="size-5" />
      </button>
      {conversation && (
        <CustomerAvatar name={name} avatarURL={conversation.thread.avatar_url} source={conversation.source} />
      )}
      <div className="min-w-0 flex-1 pl-1">
        <h2 className="truncate text-sm font-semibold sm:text-base">{name}</h2>
        {conversation && (
          <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs">
            <StatusChip tone={state.tone}>{state.label}</StatusChip>
            {reviewPending && <StatusChip tone="warning">{t("desk.reviewPending")}</StatusChip>}
            {turn?.customer_intent && <StatusChip tone="neutral">{t(`desk.intent.${turn.customer_intent}`)}</StatusChip>}
            {detail?.agent.name && (
              <span className="truncate text-muted" title={t("desk.agentLabel")}>
                {t("desk.viaAgent", { agent: detail.agent.name })}
              </span>
            )}
          </div>
        )}
      </div>
      <button
        type="button"
        className={cn(iconClass, "xl:hidden")}
        aria-label={t("desk.customerInfo")}
        aria-pressed={infoOpen}
        onClick={onToggleInfo}
      >
        <Info aria-hidden="true" className="size-5" />
      </button>
      <Popover>
        <PopoverTrigger className={iconClass} aria-label={t("desk.moreActions")}>
          <MoreVertical aria-hidden="true" className="size-5" />
        </PopoverTrigger>
        <PopoverContent align="end" className="w-56">
          {(access.canTake || access.canTakeOver) && (
            <button type="button" className={menuItemClass} disabled={disabled} onClick={onTake}>
              {access.canTake ? t("desk.actions.take") : t("desk.actions.takeOver")}
            </button>
          )}
          {access.canRelease && (
            <button type="button" className={menuItemClass} disabled={disabled} onClick={onRelease}>
              {t("desk.actions.release")}
            </button>
          )}
          {access.canReturnToBot && (
            <button type="button" className={menuItemClass} disabled={disabled} onClick={onReturnToBot}>
              {t("desk.actions.returnToBot")}
            </button>
          )}
          {access.canClose && (
            <button type="button" className={menuItemClass} disabled={disabled} onClick={onClose}>
              {t("desk.actions.close")}
            </button>
          )}
          <button type="button" className={menuItemClass} disabled={loading} onClick={onRefresh}>
            {t("desk.refresh")}
          </button>
        </PopoverContent>
      </Popover>
    </header>
  );
}

"use client";

import { ArrowLeft, Info, MoreVertical } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger, buttonVariants, cn } from "@hexta/ui";
import { StatusChip, buttonClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { useAuthStore } from "@/store/useAuthStore";
import type { MessagingDetail } from "../../services/messaging";
import type { ThreadAccess } from "../../utils";
import { turnState } from "../../utils";
import { CustomerAvatar } from "./customer-avatar";

const iconClass = buttonVariants({ variant: "ghost", size: "icon", className: "shrink-0 rounded-full" });
const menuItemClass =
  "flex w-full items-center rounded-md px-3 py-2 text-left text-sm hover:bg-background disabled:pointer-events-none disabled:opacity-50";

/**
 * One-line conversation header: back (small screens), the customer with the channel badge and handling state, the
 * main action (claim), and the rest (handoff, return to bot, refresh) in a "more" menu. On small screens an info
 * button toggles the customer panel.
 */
export function ThreadHeader({
  detail,
  access,
  disabled,
  loading,
  infoOpen,
  onBack,
  onToggleInfo,
  onClaim,
  onHandoff,
  onReturnToBot,
  onRefresh,
}: {
  detail: MessagingDetail | null;
  access: ThreadAccess;
  /** Busy, or a send is uncertain: commands could act on stale state. */
  disabled: boolean;
  loading: boolean;
  infoOpen: boolean;
  onBack: () => void;
  onToggleInfo: () => void;
  onClaim: () => void;
  onHandoff: () => void;
  onReturnToBot: () => void;
  onRefresh: () => void;
}) {
  const t = useT();
  const userID = useAuthStore((state) => state.user?.id);
  const turn = detail?.conversation.turn;
  const state = turnState(t, turn, userID);
  const name = detail?.conversation.thread.display_name ?? t("desk.conversation");
  // While replies are locked the reply bar carries the claim button, so the header does not repeat it.
  const showClaim = access.canClaim && access.canReply;
  return (
    <header className="flex min-h-14 shrink-0 items-center gap-2 border-b border-border px-2 py-1.5 sm:px-3">
      <button type="button" className={cn(iconClass, "lg:hidden")} aria-label={t("desk.back")} onClick={onBack}>
        <ArrowLeft aria-hidden="true" className="size-5" />
      </button>
      {detail && (
        <CustomerAvatar
          name={name}
          avatarURL={detail.conversation.thread.avatar_url}
          source={detail.conversation.source}
        />
      )}
      <div className="min-w-0 flex-1 pl-1">
        <h2 className="truncate text-sm font-semibold sm:text-base">{name}</h2>
        {turn && (
          <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs">
            <StatusChip tone={state.tone}>{state.label}</StatusChip>
            {turn.needs_human && turn.lifecycle === "open" && (
              <StatusChip tone="warning">{t("desk.needsHuman")}</StatusChip>
            )}
            {turn.customer_intent && <StatusChip tone="neutral">{t(`desk.intent.${turn.customer_intent}`)}</StatusChip>}
          </div>
        )}
      </div>
      {showClaim && (
        <button type="button" disabled={disabled} className={cn(buttonClass, "hidden sm:inline-flex")} onClick={onClaim}>
          {access.assigned ? t("desk.actions.takeControl") : t("desk.actions.claim")}
        </button>
      )}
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
        <PopoverContent align="end" className="w-52">
          {showClaim && (
            <button type="button" className={`${menuItemClass} sm:hidden`} disabled={disabled} onClick={onClaim}>
              {access.assigned ? t("desk.actions.takeControl") : t("desk.actions.claim")}
            </button>
          )}
          {access.canHandoff && (
            <button type="button" className={menuItemClass} disabled={disabled} onClick={onHandoff}>
              {t("desk.actions.handoff")}
            </button>
          )}
          {access.canReturn && (
            <button type="button" className={menuItemClass} disabled={disabled} onClick={onReturnToBot}>
              {t("desk.actions.returnToBot")}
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

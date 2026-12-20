"use client";

import { Bell } from "lucide-react";
import { buttonVariants, cn } from "@hexta/ui";
import { useT } from "@/lib/i18n/provider";

/** Desk header bell: how many conversations wait for staff (as a badge); opens the waiting filter. */
export function WaitingStaffButton({
  count,
  active,
  onOpen,
}: {
  /** null while the first poll has not answered. */
  count: number | null;
  active: boolean;
  onOpen: () => void;
}) {
  const t = useT();
  const label = count === null ? t("desk.waiting.unknown") : t("desk.waiting.count", { count });
  return (
    <button
      type="button"
      className={cn(
        buttonVariants({ variant: "ghost", size: "sm" }),
        "h-8 gap-1 rounded-full px-2",
        active && "bg-primary/10 text-primary",
        count ? "text-warning" : "text-muted",
      )}
      aria-pressed={active}
      aria-label={count === null ? label : t("desk.waiting.aria", { count })}
      title={label}
      onClick={onOpen}
    >
      <Bell aria-hidden="true" className="size-4" />
      {!!count && (
        <span aria-hidden className="min-w-5 rounded-full bg-warning px-1.5 text-xs font-semibold leading-5 text-white">
          {count > 999 ? "999+" : count}
        </span>
      )}
      <span aria-live="polite" className="sr-only">
        {label}
      </span>
    </button>
  );
}

"use client";

import { useState } from "react";
import { Popover, PopoverContent, PopoverTrigger } from "@hexta/ui";
import { useT } from "@/lib/i18n/provider";
import type { NavGroup } from "./nav-config";

/** A sidebar group in the collapsed icon rail: its icon opens the group's links beside the rail. */
export function NavRailGroup({
  group,
  containsActive,
  children,
}: {
  group: NavGroup;
  containsActive: boolean;
  children: React.ReactNode;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const Icon = group.icon;
  const label = t(group.label);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        aria-label={label}
        title={label}
        className={`mx-auto grid size-10 place-items-center rounded-lg hover:bg-background ${containsActive ? "bg-primary/10 text-primary" : "text-muted"}`}
      >
        <Icon aria-hidden className="size-5" />
      </PopoverTrigger>
      <PopoverContent side="right" align="start" sideOffset={8} className="w-56 p-2">
        <p className="px-3 pb-1 text-xs font-semibold uppercase tracking-wide text-muted">{label}</p>
        {/* Following a link closes the flyout; the rail itself stays mounted across pages. */}
        <div className="flex flex-col gap-0.5" onClick={() => setOpen(false)}>
          {children}
        </div>
      </PopoverContent>
    </Popover>
  );
}

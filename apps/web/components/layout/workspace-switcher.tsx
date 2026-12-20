"use client";

import { useEffect, useRef, useState } from "react";
import Link from "next/link";
import { Check, ChevronsUpDown } from "lucide-react";
import type { Tenant } from "@hexta/sdk";
import { useT } from "@/lib/i18n/provider";

/** Current workspace name and role; opens a list of the user's workspaces to switch to. */
export function WorkspaceSwitcher({
  current,
  tenants,
  roleLabel,
  collapsed = false,
}: {
  current: Tenant;
  tenants: Tenant[];
  roleLabel: string;
  /** Icon rail: only the workspace initial shows; the list opens beside the rail. */
  collapsed?: boolean;
}) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const buttonRef = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!open) return;
    function onPointerDown(event: PointerEvent) {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false);
    }
    function onKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape") {
        setOpen(false);
        buttonRef.current?.focus();
      }
    }
    document.addEventListener("pointerdown", onPointerDown);
    document.addEventListener("keydown", onKeyDown);
    return () => {
      document.removeEventListener("pointerdown", onPointerDown);
      document.removeEventListener("keydown", onKeyDown);
    };
  }, [open]);
  return (
    <div ref={rootRef} className="relative border-t border-border p-2">
      <button
        ref={buttonRef}
        type="button"
        aria-expanded={open}
        aria-controls="workspace-switcher"
        aria-label={`${t("shell.changeWorkspace")}: ${current.name}`}
        onClick={() => setOpen((value) => !value)}
        title={current.name}
        className={`flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left hover:bg-background ${collapsed ? "md:justify-center md:px-0" : ""}`}
      >
        {collapsed && (
          <span aria-hidden className="hidden size-8 place-items-center rounded-lg bg-primary/10 text-sm font-semibold uppercase text-primary md:grid">
            {current.name.trim().charAt(0) || "?"}
          </span>
        )}
        <span className={`min-w-0 flex-1 ${collapsed ? "md:hidden" : ""}`}>
          <span className="block truncate font-semibold">{current.name}</span>
          <span className="block text-xs text-muted">{roleLabel}</span>
        </span>
        <ChevronsUpDown aria-hidden className={`h-4 w-4 shrink-0 text-muted ${collapsed ? "md:hidden" : ""}`} />
      </button>
      {open && (
        <ul
          id="workspace-switcher"
          className={`absolute bottom-full z-20 mb-1 max-h-72 ${collapsed ? "inset-x-2 md:right-auto md:left-2 md:w-60" : "inset-x-2"} overflow-y-auto rounded-lg border border-border bg-surface p-1 shadow-lg`}
        >
          {tenants.map((row) => {
            const selected = row.id === current.id;
            return (
              <li key={row.id}>
                <Link
                  href={`/tenants/${row.id}/inbox`}
                  aria-current={selected ? "true" : undefined}
                  onClick={() => setOpen(false)}
                  className={`flex min-h-9 items-center gap-2 rounded-md px-2 text-sm hover:bg-background ${selected ? "font-semibold" : ""}`}
                >
                  <span className="min-w-0 flex-1 truncate">{row.name}</span>
                  {selected && <Check aria-hidden className="h-4 w-4 shrink-0 text-primary" />}
                </Link>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

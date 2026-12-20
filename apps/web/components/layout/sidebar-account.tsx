"use client";

import { useEffect } from "react";
import Link from "next/link";
import { LayoutDashboard, LogOut, User } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger, ThemeToggle } from "@hexta/ui";
import { LocaleSwitch, useSignOut } from "@/components/auth-nav";
import { useT } from "@/lib/i18n/provider";
import { useAuthStore } from "@/store/useAuthStore";

const menuItemClass =
  "flex min-h-9 w-full items-center gap-2 rounded-md px-2 text-left text-sm hover:bg-background disabled:pointer-events-none disabled:opacity-50";

/**
 * The signed-in account at the foot of the workspace sidebar. One row (or one icon when the sidebar is collapsed)
 * that opens language, theme, the workspace list and sign-out, so the workspace needs no header bar above the page.
 */
export function SidebarAccount({ collapsed }: { collapsed: boolean }) {
  const t = useT();
  const user = useAuthStore((state) => state.user);
  const initialize = useAuthStore((state) => state.initialize);
  const { signOut, signingOut, error } = useSignOut();
  useEffect(() => {
    initialize();
  }, [initialize]);
  const email = user?.email || t("auth.account");
  return (
    <div className="border-t border-border p-2">
      <Popover>
        <PopoverTrigger
          aria-label={`${t("shell.accountMenu")}: ${email}`}
          title={email}
          className={`flex min-h-10 w-full items-center gap-2 rounded-lg px-2 text-left text-sm hover:bg-background ${collapsed ? "md:justify-center md:px-0" : ""}`}
        >
          <span className="grid size-7 shrink-0 place-items-center rounded-full bg-primary/10 text-primary">
            <User aria-hidden className="size-4" />
          </span>
          <span className={`min-w-0 flex-1 truncate ${collapsed ? "md:hidden" : ""}`}>{email}</span>
        </PopoverTrigger>
        <PopoverContent side="top" align="start" className="w-60 p-2">
          <p className="truncate px-2 pb-2 text-xs text-muted" title={email}>
            {email}
          </p>
          <div className="flex items-center gap-1 px-1 pb-1">
            <LocaleSwitch />
            <ThemeToggle className="h-8 w-8 shadow-none" />
          </div>
          <Link href="/tenants" className={menuItemClass}>
            <LayoutDashboard aria-hidden className="size-4 text-muted" />
            {t("auth.myWorkspaces")}
          </Link>
          <button type="button" className={`${menuItemClass} hover:text-destructive`} disabled={signingOut} onClick={() => void signOut()}>
            <LogOut aria-hidden className="size-4 text-muted" />
            {signingOut ? t("auth.signingOut") : t("auth.signOut")}
          </button>
          {error && (
            <p role="alert" className="px-2 pt-1 text-xs text-destructive">
              {error}
            </p>
          )}
        </PopoverContent>
      </Popover>
    </div>
  );
}

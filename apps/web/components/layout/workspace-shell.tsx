"use client";

import Image from "next/image";
import Link from "next/link";
import { useParams, usePathname } from "next/navigation";
import { PanelLeftClose, PanelLeftOpen } from "lucide-react";
import { AuthNav } from "@/components/auth-nav";
import { BrandLogo } from "@/components/brand-logo";
import { useT } from "@/lib/i18n/provider";
import { useAuthStore } from "@/store/useAuthStore";
import { SidebarAccount } from "./sidebar-account";
import { SidebarNav } from "./sidebar-nav";
import { useSidebarCollapsed } from "./use-sidebar-collapsed";
import { useWorkspaceLoader } from "./use-workspace-loader";
import { WorkspaceContext, type WorkspaceRole } from "./workspace-context";
import { WorkspaceGate } from "./workspace-gate";
import { WorkspaceSwitcher } from "./workspace-switcher";

/** Pages that lay out their own full-height columns and so get no page padding (below the tenant base path). */
const fullBleedPages = ["inbox"];

/**
 * Dashboard layout. Inside a workspace: a full-height sidebar (collapsible to an icon rail) that also carries the
 * account menu, so the page starts at the top of the screen with no header bar. Outside one (workspace list,
 * registration) or while it cannot be shown: a simple header above the page.
 */
export function WorkspaceShell({ children }: { children: React.ReactNode }) {
  const params = useParams();
  const tenantID = typeof params.tenantId === "string" ? params.tenantId : "";
  const pathname = usePathname();
  const t = useT();
  const { collapsed, toggle } = useSidebarCollapsed();
  const userID = useAuthStore((state) => state.user?.id);
  const { tenants, tenant, error, resolving, reload } = useWorkspaceLoader(tenantID);
  const isOwner = !!tenant && !!userID && tenant.owner_id === userID;
  const role: WorkspaceRole = isOwner ? "owner" : "member";
  const page = (
    <WorkspaceGate tenantID={tenantID} tenant={tenant} resolving={resolving} error={error}>
      {children}
    </WorkspaceGate>
  );

  const base = `/tenants/${tenantID}/`;
  const fullBleed = fullBleedPages.some((path) => pathname === `${base}${path}`);

  if (tenantID && !resolving && !error && tenant) {
    return (
      <WorkspaceContext.Provider value={{ tenant, tenants, role, isOwner, reload }}>
        <div className="flex min-h-screen flex-col bg-background md:flex-row">
          <aside
            className={`flex shrink-0 flex-col border-b border-border bg-surface md:sticky md:top-0 md:h-screen md:border-b-0 md:border-r ${collapsed ? "md:w-16" : "md:w-60"}`}
          >
            <div className={`flex min-h-14 items-center gap-2 border-b border-border px-4 ${collapsed ? "md:flex-col md:justify-center md:gap-1 md:px-2 md:py-2" : ""}`}>
              <Link href="/tenants" className="flex min-w-0 flex-1 items-center" aria-label="Hexta">
                <BrandLogo className={`w-28 ${collapsed ? "md:hidden" : ""}`} />
                {collapsed && (
                  <Image src="/brand/hexta-icon.png" alt="" width={32} height={32} className="hidden size-8 md:block" />
                )}
              </Link>
              <button
                type="button"
                onClick={toggle}
                aria-label={collapsed ? t("shell.expandSidebar") : t("shell.collapseSidebar")}
                title={collapsed ? t("shell.expandSidebar") : t("shell.collapseSidebar")}
                className="hidden size-8 shrink-0 place-items-center rounded-lg text-muted hover:bg-background hover:text-foreground md:grid"
              >
                {collapsed ? <PanelLeftOpen aria-hidden className="size-4" /> : <PanelLeftClose aria-hidden className="size-4" />}
              </button>
            </div>
            <SidebarNav tenantID={tenantID} collapsed={collapsed} />
            <WorkspaceSwitcher current={tenant} tenants={tenants} roleLabel={t(`roles.${role}`)} collapsed={collapsed} />
            <SidebarAccount collapsed={collapsed} />
          </aside>
          <main className={`min-w-0 flex-1 ${fullBleed ? "" : "p-5"}`}>{page}</main>
        </div>
      </WorkspaceContext.Provider>
    );
  }

  return (
    <WorkspaceContext.Provider value={{ tenant: resolving || tenant?.id !== tenantID ? null : tenant, tenants, role, isOwner, reload }}>
      <div className="min-h-screen bg-background">
        <header className="border-b border-border bg-surface">
          <div className="flex flex-wrap items-center justify-between gap-4 px-5 py-3">
            <Link href="/tenants" className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <BrandLogo />
              <span className="text-sm font-normal text-muted">
                {tenantID ? t("shell.businessWorkspace") : t("shell.yourAccount")}
              </span>
            </Link>
            <AuthNav />
          </div>
        </header>
        <main className={tenantID ? "min-w-0 p-5" : "mx-auto min-w-0 max-w-5xl p-5 md:py-10"}>{page}</main>
      </div>
    </WorkspaceContext.Provider>
  );
}

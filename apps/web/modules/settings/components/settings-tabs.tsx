"use client";

import { useParams, usePathname } from "next/navigation";
import { settingsNav } from "@/components/layout/nav-config";
import { useT } from "@/lib/i18n/provider";

/**
 * Frame shared by every settings page. The sidebar is the only navigation between settings pages (owner decision
 * 2026-12-20: no horizontal tab bar), so this keeps just a page heading for assistive technology.
 */
export function SettingsTabs({ children }: { children: React.ReactNode }) {
  const params = useParams();
  const tenantID = typeof params.tenantId === "string" ? params.tenantId : "";
  const pathname = usePathname();
  const t = useT();
  const current = settingsNav.find((item) => pathname === `/tenants/${tenantID}/${item.path}`);
  return (
    <div className="space-y-5">
      <h1 className="sr-only">{current ? `${t("shell.settings")} › ${t(current.label)}` : t("shell.settings")}</h1>
      {children}
    </div>
  );
}

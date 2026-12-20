"use client";

import { useState } from "react";
import { usePathname } from "next/navigation";
import { useT } from "@/lib/i18n/provider";
import { navGroups } from "./nav-config";
import { useWorkspace } from "./workspace-context";
import { NavGroupSection } from "./nav-group-section";
import { NavLink } from "./nav-link";
import { NavRailGroup } from "./nav-rail-group";

/**
 * Grouped workspace navigation. The group holding the current page opens whenever navigation enters it. Collapsed
 * (medium screens and up) it is an icon rail whose groups open their links beside it.
 */
export function SidebarNav({ tenantID, collapsed = false }: { tenantID: string; collapsed?: boolean }) {
  const t = useT();
  const pathname = usePathname();
  const { isOwner } = useWorkspace();
  const groups = navGroups.filter((group) => !group.hidden && (isOwner || !group.ownerOnly));
  const base = `/tenants/${tenantID}`;
  const isActive = (path: string) => pathname === `${base}/${path}` || pathname.startsWith(`${base}/${path}/`);
  const activeGroup = groups.find((group) => group.items.some((item) => isActive(item.path)))?.id ?? null;
  const [openGroups, setOpenGroups] = useState<string[]>([]);
  const [seenActiveGroup, setSeenActiveGroup] = useState<string | null>(null);
  if (activeGroup !== seenActiveGroup) {
    setSeenActiveGroup(activeGroup);
    if (activeGroup && !openGroups.includes(activeGroup)) setOpenGroups([...openGroups, activeGroup]);
  }
  const toggle = (id: string) =>
    setOpenGroups((current) => (current.includes(id) ? current.filter((g) => g !== id) : [...current, id]));
  const links = (group: (typeof groups)[number]) =>
    group.items.map((item) => (
      <NavLink key={item.path} href={`${base}/${item.path}`} active={isActive(item.path)}>
        {t(item.label)}
      </NavLink>
    ));
  return (
    <nav aria-label={t("shell.navLabel")} className="flex flex-1 flex-col gap-1 overflow-y-auto p-2">
      {collapsed && (
        <div className="hidden flex-col gap-1 md:flex">
          {groups.map((group) => (
            <NavRailGroup key={group.id} group={group} containsActive={group.id === activeGroup}>
              {links(group)}
            </NavRailGroup>
          ))}
        </div>
      )}
      <div className={`flex flex-col gap-1 ${collapsed ? "md:hidden" : ""}`}>
        {groups.map((group) => (
          <NavGroupSection
            key={group.id}
            group={group}
            open={openGroups.includes(group.id)}
            containsActive={group.id === activeGroup}
            onToggle={() => toggle(group.id)}
          >
            {links(group)}
          </NavGroupSection>
        ))}
      </div>
    </nav>
  );
}

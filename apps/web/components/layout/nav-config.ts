import { BarChart3, ClipboardList, LayoutDashboard, Megaphone, MessagesSquare, ScrollText, Settings, ShoppingBag, type LucideIcon } from "lucide-react";
import type { MessageKey } from "@/lib/i18n/translate";

export interface NavItem {
  /** Path below `/tenants/:tenantId/`. */
  path: string;
  label: MessageKey;
  /** Shown only to people who may approve on some channel. */
  approver?: boolean;
}

/** A sidebar group; one per frontend domain module. */
export interface NavGroup {
  id: string;
  label: MessageKey;
  icon: LucideIcon;
  items: NavItem[];
  /** Hidden for members. Navigation only; the API still authorizes every request. */
  ownerOnly?: boolean;
  /** Shown only to people with a channel they can see, which is none while publishing is off. */
  publishing?: boolean;
}

export const settingsNav: NavItem[] = [
  { path: "settings/members", label: "nav.members" },
  { path: "settings/channels", label: "nav.channels" },
  { path: "settings/reply-mode", label: "nav.replyMode" },
  { path: "settings/inboxes", label: "nav.botsInboxes" },
  { path: "settings/knowledge", label: "nav.knowledge" },
  { path: "settings/quick-replies", label: "nav.quickReplies" },
  { path: "settings/script-permissions", label: "nav.scriptPermissions" },
  { path: "settings/subscription", label: "nav.plan" },
];

export const navGroups: NavGroup[] = [
  {
    id: "overview",
    label: "nav.groups.overview",
    icon: LayoutDashboard,
    ownerOnly: true,
    items: [{ path: "overview", label: "nav.overview" }],
  },
  {
    id: "statistics",
    label: "nav.groups.statistics",
    icon: BarChart3,
    items: [{ path: "statistics", label: "nav.statistics" }],
  },
  {
    id: "conversations",
    label: "nav.groups.conversations",
    icon: MessagesSquare,
    items: [
      { path: "inbox", label: "nav.inbox" },
      { path: "storefront", label: "nav.consultant" },
    ],
  },
  {
    id: "publishing",
    label: "nav.groups.publishing",
    icon: Megaphone,
    publishing: true,
    items: [
      { path: "publishing/calendar", label: "nav.calendar" },
      { path: "publishing/posts", label: "nav.posts" },
      { path: "publishing/library", label: "nav.library" },
      { path: "publishing/bulk", label: "nav.bulk" },
      { path: "publishing/approvals", label: "nav.approvals", approver: true },
    ],
  },
  {
    id: "sales",
    label: "nav.groups.sales",
    icon: ShoppingBag,
    items: [
      { path: "orders", label: "nav.orders" },
      { path: "customers", label: "nav.customers" },
      { path: "products", label: "nav.products" },
    ],
  },
  {
    id: "operations",
    label: "nav.groups.operations",
    icon: ClipboardList,
    items: [
      { path: "work", label: "nav.work" },
      { path: "workflows", label: "nav.workflows" },
    ],
  },
  {
    id: "scripts",
    label: "nav.groups.scripts",
    icon: ScrollText,
    items: [{ path: "scripts", label: "nav.scripts" }],
  },
  { id: "settings", label: "shell.settings", icon: Settings, items: settingsNav },
];

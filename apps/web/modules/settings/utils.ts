import type { ChipTone } from "@/components/primitives";
import type { Translate } from "@/lib/i18n/translate";
import type { ChannelConnection, ChannelPlatform, ConnectionStatus } from "./types";

export const platformLabel: Record<ChannelPlatform, string> = {
  facebook: "Facebook",
  telegram: "Telegram",
  testplatform: "Test platform",
};

/** Connection types in the order the "add connection" picker and filters show them, when the API list is unavailable. */
export const channelPlatforms: ChannelPlatform[] = ["facebook", "telegram"];

/** Every type this app can render; the test platform appears only when the API lists it or a connection uses it. */
export const knownPlatforms: ChannelPlatform[] = [...channelPlatforms, "testplatform"];

export const isChannelPlatform = (value: string): value is ChannelPlatform =>
  (knownPlatforms as string[]).includes(value);

export const connectionTone: Record<ConnectionStatus, ChipTone> = {
  active: "success",
  paused: "warning",
  auth_expired: "danger",
  disconnected: "neutral",
};

// Mirrors the API check: numeric bot ID, colon, secret from @BotFather.
export const telegramTokenPattern = /^[0-9]{1,20}:[A-Za-z0-9_-]{30,80}$/;

const loopbackHosts = ["localhost", "127.0.0.1", "[::1]"];

/**
 * Mirrors the API's shape check of a test platform URL: an https origin (http only to a loopback host, for local
 * development), without user info, path, query or fragment. The connector decides which addresses it calls.
 */
export function isTestPlatformURL(value: string): boolean {
  const raw = value.trim();
  if (!raw || raw.length > 512) return false;
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    return false;
  }
  const loopback = loopbackHosts.includes(url.hostname) || url.hostname.endsWith(".localhost");
  const scheme = url.protocol === "https:" || (url.protocol === "http:" && loopback);
  return scheme && !url.username && !url.password && url.pathname === "/" && !url.search && !url.hash && !raw.endsWith("?") && !raw.endsWith("#");
}

/** Display name of any connection: @handle when the platform has one, else account name, else ID. */
export const connectionName = (row: ChannelConnection) =>
  row.account_username ? `@${row.account_username}` : row.account_name || row.account_id;

const roles = ["owner", "admin", "member"] as const;
const inviteStatuses = ["pending", "accepted", "declined", "revoked", "expired"] as const;
type InviteStatus = (typeof inviteStatuses)[number];

const inviteTone: Record<InviteStatus, ChipTone> = {
  pending: "warning",
  accepted: "success",
  declined: "neutral",
  revoked: "neutral",
  expired: "neutral",
};

export function roleLabel(t: Translate, role: string) {
  return (roles as readonly string[]).includes(role) ? t(`members.roles.${role as (typeof roles)[number]}`) : role;
}

export function inviteChip(t: Translate, status: string): { label: string; tone: ChipTone } {
  const known = (inviteStatuses as readonly string[]).includes(status) ? (status as InviteStatus) : null;
  return known
    ? { label: t(`members.status.${known}`), tone: inviteTone[known] }
    : { label: t("members.status.other"), tone: "neutral" };
}

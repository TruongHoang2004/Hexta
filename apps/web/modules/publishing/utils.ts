import type { ChannelAccess, Post, PostAction } from "./types";

export const maxPostText = 63206;

/** What the person can ask for; the API decides. */
export function postActions(post: Post, access?: ChannelAccess): PostAction[] {
  if (!access) return [];
  const create = access.can_create;
  switch (post.status) {
    case "draft":
    case "rejected":
      if (!create) return [];
      // Submitting needs a time already set.
      return ["edit", ...(post.scheduled_at ? (["submit"] as const) : []), "publish", "cancel"];
    case "scheduled":
    case "failed":
      return create ? ["edit", "publish", "cancel"] : [];
    case "pending_approval":
      return [
        ...(access.can_approve ? (["approve", "reject"] as const) : []),
        ...(create ? (["edit", "cancel"] as const) : []),
      ];
    case "unknown":
      return access.can_publish_directly ? ["resolvePublished", "resolveMissing"] : [];
    default:
      return [];
  }
}

/** The platform is about to answer, so the list should keep refreshing. */
export function inFlight(post: Post, now: number): boolean {
  if (post.status === "publishing" || post.status === "processing") return true;
  const due = post.retry_at ?? post.scheduled_at;
  return post.status === "scheduled" && !!due && new Date(due).getTime() - now < 60_000;
}

const pad = (n: number) => String(n).padStart(2, "0");

/** Value of a datetime-local input, in the browser's time zone. */
export function toLocalInput(date: Date): string {
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export const postLink = (post: Post) =>
  post.status === "published" && post.external_post_id
    ? `https://www.facebook.com/${encodeURIComponent(post.external_post_id)}`
    : "";

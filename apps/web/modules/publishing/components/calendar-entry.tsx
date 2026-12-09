"use client";

import { useT } from "@/lib/i18n/provider";
import type { Post } from "../types";

interface Props {
  post: Post;
  channel: string;
  locale: string;
  selected: boolean;
  onSelect: () => void;
}

const attention = new Set(["failed", "unknown", "pending_approval", "rejected"]);

/** One post inside a calendar day: time, status and the start of its text. */
export function CalendarEntry({ post, channel, locale, selected, onSelect }: Props) {
  const t = useT();
  const time = new Date(post.scheduled_at!).toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" });
  return (
    <button
      type="button"
      aria-pressed={selected}
      title={channel}
      onClick={onSelect}
      className={`block w-full min-w-0 rounded-md border px-1.5 py-1 text-left text-xs hover:bg-background ${selected ? "border-primary" : attention.has(post.status) ? "border-warning bg-warning/15" : post.status === "published" ? "border-success bg-success/15" : "border-border"}`}
    >
      <span className="block font-medium">
        {time} · {t(`posts.status.${post.status}`)}
      </span>
      <span className="block truncate text-muted">{post.content || post.link_url || (post.media_kind === "video" ? "Video" : t("posts.photos.count", { count: post.media_ids?.length ?? 0 }))}</span>
    </button>
  );
}

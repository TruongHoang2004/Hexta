"use client";

import { StatusChip, secondaryClass, type ChipTone } from "@/components/primitives";
import { useLocale, useT } from "@/lib/i18n/provider";
import type { MessageKey } from "@/lib/i18n/translate";
import type { ChannelAccess, Photo, Post, PostAction, PostStatus } from "../types";
import { postActions, postLink } from "../utils";
import { PhotoThumb } from "./photo-thumb";

const tones: Record<PostStatus, ChipTone> = {
  draft: "neutral",
  pending_approval: "warning",
  rejected: "danger",
  scheduled: "neutral",
  publishing: "target",
  processing: "target",
  published: "success",
  failed: "danger",
  unknown: "warning",
  cancelled: "neutral",
};

const knownErrors = [
  "auth_expired",
  "permission_missing",
  "rate_limit",
  "invalid_content",
  "channel_inactive",
  "expired",
  "transport",
] as const;

interface Props {
  post: Post;
  photos: Record<string, Photo>;
  access?: ChannelAccess;
  busy: boolean;
  onAction: (action: PostAction, post: Post) => void;
}

/** One post: where and when it goes, what happened, and what can be done. */
export function PostCard({ post, photos, access, busy, onAction }: Props) {
  const t = useT();
  const locale = useLocale();
  const format = (value: string) =>
    new Date(value).toLocaleString(locale === "vi" ? "vi-VN" : "en-US", { dateStyle: "medium", timeStyle: "short" });
  const category = knownErrors.find((key) => key === post.error_category);
  const problem: MessageKey | "" =
    post.status === "unknown"
      ? "posts.errors.unknown"
      : post.error_code === "confirmed_not_published"
        ? "posts.errors.confirmed_missing"
        : category
          ? `posts.errors.${category}`
          : "";
  const link = postLink(post);
  return (
    <article className="space-y-2 rounded-xl border border-border bg-surface p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm font-medium">
          {access?.name || post.channel_id}
          {post.media_kind === "video" && <span className="ml-2 text-xs text-muted">{post.reel ? "Reel" : "Video"}</span>}
        </p>
        <div className="flex items-center gap-2">
          {post.scheduled_at && <time className="text-xs text-muted">{format(post.scheduled_at)}</time>}
          <StatusChip tone={tones[post.status]}>{t(`posts.status.${post.status}`)}</StatusChip>
        </div>
      </div>
      {post.content && <p className="line-clamp-4 whitespace-pre-wrap break-words text-sm">{post.content}</p>}
      {!!post.media_ids?.length && (
        <ul className="flex flex-wrap gap-2">
          {post.media_ids.map((id, index) => (
            <li key={id}>
              <PhotoThumb photo={photos[id]} label={t("posts.photos.alt", { number: index + 1 })} />
            </li>
          ))}
        </ul>
      )}
      {post.link_url && <p className="break-all text-xs text-muted">{post.link_url}</p>}
      {problem && (
        <p className="text-sm text-error">
          {t(problem)}
          {post.retry_at && post.status === "scheduled" ? ` ${t("posts.retryAt", { time: format(post.retry_at) })}` : ""}
        </p>
      )}
      {post.status === "rejected" && post.review_note && <p className="text-sm text-muted">{post.review_note}</p>}
      <div className="flex flex-wrap items-center gap-2">
        {link && (
          <a className="text-sm text-primary underline" href={link} target="_blank" rel="noreferrer">
            {t("posts.view")}
          </a>
        )}
        {postActions(post, access).map((action) => (
          <button key={action} type="button" className={secondaryClass} disabled={busy} onClick={() => onAction(action, post)}>
            {action === "publish" && post.status === "failed" ? t("posts.actions.retry") : t(`posts.actions.${action}`)}
          </button>
        ))}
      </div>
    </article>
  );
}

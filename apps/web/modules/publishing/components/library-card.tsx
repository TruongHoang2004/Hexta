"use client";

import { StatusChip, secondaryClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { ChannelAccess, LibraryItem, Photo } from "../types";
import { PhotoThumb } from "./photo-thumb";

interface Props {
  item: LibraryItem;
  channels: ChannelAccess[];
  photos: Record<string, Photo>;
  busy: boolean;
  onUse: () => void;
  onEdit: () => void;
  onRestore: () => void;
  onDelete: () => void;
}

/** One saved item and what can be done with it. The API decides; buttons only follow the known roles. */
export function LibraryCard({ item, channels, photos, busy, onUse, onEdit, onRestore, onDelete }: Props) {
  const t = useT();
  const channel = channels.find((c) => c.channel_id === item.channel_id);
  const authors = item.channel_id ? !!channel?.can_create : channels.some((c) => c.can_create);
  const posts = channels.some((c) => c.can_create);
  const button = (label: string, action: () => void) => (
    <button type="button" className={secondaryClass} disabled={busy} onClick={action}>
      {label}
    </button>
  );
  return (
    <article className="space-y-2 rounded-xl border border-border bg-surface p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="min-w-0 break-words font-medium">{item.title || t("posts.library.untitled")}</h3>
        <div className="flex items-center gap-2 text-xs text-muted">
          <span>{channel?.name ?? t("posts.library.anyChannel")}</span>
          <StatusChip>{t("posts.library.used", { count: item.publish_count })}</StatusChip>
        </div>
      </div>
      {item.content && <p className="line-clamp-4 whitespace-pre-wrap break-words text-sm">{item.content}</p>}
      {item.link_url && <p className="break-all text-xs text-muted">{item.link_url}</p>}
      {!!item.media_ids?.length && (
        <ul className="flex flex-wrap gap-2">
          {item.media_ids.map((id, index) => (
            <li key={id}>
              <PhotoThumb photo={photos[id]} label={t("posts.photos.alt", { number: index + 1 })} />
            </li>
          ))}
        </ul>
      )}
      <div className="flex flex-wrap gap-2">
        {!item.archived_at && posts && button(t("posts.library.use"), onUse)}
        {!item.archived_at && authors && button(t("posts.actions.edit"), onEdit)}
        {item.archived_at && authors && button(t("posts.library.restore"), onRestore)}
        {authors && button(t("posts.library.remove"), onDelete)}
      </div>
    </article>
  );
}

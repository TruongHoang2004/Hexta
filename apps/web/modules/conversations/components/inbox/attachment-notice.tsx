"use client";

import { useT } from "@/lib/i18n/provider";
import { platformLabel, type ChannelPlatform } from "@/modules/settings";
import type { MessageAttachment } from "../../services/messaging";
import { isMediaPending, mediaKindName } from "../../utils";

/**
 * An attachment that cannot be shown inline: still processing (announced as a status), failed, expired by
 * retention, or unavailable (media service unreachable, or a ready attachment returned without URLs).
 */
export function AttachmentNotice({
  attachment,
  platform,
}: {
  attachment: MessageAttachment;
  platform: ChannelPlatform | null;
}) {
  const t = useT();
  const kind = mediaKindName(t, attachment.kind);
  if (isMediaPending(attachment)) {
    return (
      <p
        role="status"
        className="flex items-center gap-2 rounded-lg border border-border bg-background px-3 py-2 text-sm text-muted"
      >
        <span
          aria-hidden="true"
          className="size-4 shrink-0 animate-spin rounded-full border-2 border-muted/40 border-t-primary motion-reduce:animate-none"
        />
        {t("desk.media.processing", { kind })}
      </p>
    );
  }
  const text =
    attachment.status === "deleted"
      ? t("desk.media.deleted")
      : attachment.status === "failed"
        ? t("desk.media.failed", {
            kind,
            channel: platform ? platformLabel[platform] : t("desk.media.theChannel"),
          })
        : t("desk.media.unavailable", { kind });
  return <p className="rounded-lg border border-dashed border-border p-2 text-sm text-muted">{text}</p>;
}

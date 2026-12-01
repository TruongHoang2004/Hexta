"use client";

import type { ChannelPlatform } from "@/modules/settings";
import type { MessageAttachment } from "../../services/messaging";
import { AttachmentFile } from "./attachment-file";
import { AttachmentImage } from "./attachment-image";
import { AttachmentNotice } from "./attachment-notice";
import { AttachmentVideo } from "./attachment-video";

/** A message's stored attachments in send order: ready media inline, every other state as a short notice. */
export function MessageAttachments({
  attachments,
  platform,
  onMediaError,
}: {
  attachments: MessageAttachment[];
  platform: ChannelPlatform | null;
  onMediaError: (mediaID: string) => void;
}) {
  if (!attachments.length) return null;
  return (
    <ul className="mt-1.5 flex flex-wrap gap-2">
      {attachments.map((attachment, index) => (
        // New presigned URLs remount the item, clearing a previous load error.
        <li key={`${index}:${attachment.media_id}:${attachment.status}:${attachment.url ?? ""}`} className="max-w-full">
          <AttachmentItem attachment={attachment} platform={platform} onMediaError={onMediaError} />
        </li>
      ))}
    </ul>
  );
}

function AttachmentItem({
  attachment,
  platform,
  onMediaError,
}: {
  attachment: MessageAttachment;
  platform: ChannelPlatform | null;
  onMediaError: (mediaID: string) => void;
}) {
  const onError = () => onMediaError(attachment.media_id);
  if (attachment.status === "ready") {
    if (attachment.kind === "image" && (attachment.thumb_url || attachment.url)) {
      return <AttachmentImage attachment={attachment} onError={onError} />;
    }
    if (attachment.kind === "video" && attachment.url) {
      return <AttachmentVideo attachment={attachment} onError={onError} />;
    }
    if (attachment.kind === "file" && attachment.url) return <AttachmentFile attachment={attachment} />;
  }
  return <AttachmentNotice attachment={attachment} platform={platform} />;
}

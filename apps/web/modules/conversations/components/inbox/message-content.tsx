"use client";

import type { ChannelPlatform } from "@/modules/settings";
import type { MessagingMessage } from "../../services/messaging";
import { attachmentsOf, unstoredMediaKinds } from "../../utils";
import { MediaPlaceholder } from "./media-placeholder";
import { MessageAttachments } from "./message-attachments";

/**
 * Message text; stored customer media (with a placeholder for kinds that were not stored, such as stickers);
 * or a placeholder for attachments the desk cannot show.
 */
export function MessageContent({
  message,
  platform,
  onMediaError,
}: {
  message: MessagingMessage;
  platform: ChannelPlatform | null;
  /** An image or video failed to load, usually because its presigned URL expired. */
  onMediaError: (mediaID: string) => void;
}) {
  if (message.content_type === "unsupported_media") {
    return <MediaPlaceholder kinds={message.placeholder_meta?.media_kinds ?? []} platform={platform} />;
  }
  if (message.content_type !== "media") {
    return <p className="mt-1 whitespace-pre-wrap break-words">{message.body}</p>;
  }
  const attachments = attachmentsOf(message);
  const unstored = unstoredMediaKinds(message);
  return (
    <>
      {message.body.trim() && <p className="mt-1 whitespace-pre-wrap break-words">{message.body}</p>}
      <MessageAttachments attachments={attachments} platform={platform} onMediaError={onMediaError} />
      {(unstored.length > 0 || !attachments.length) && <MediaPlaceholder kinds={unstored} platform={platform} />}
    </>
  );
}

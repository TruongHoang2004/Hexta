"use client";

import { useState } from "react";
import { useT } from "@/lib/i18n/provider";
import type { MessageAttachment } from "../../services/messaging";
import { mediaKindName } from "../../utils";

/** An inline player that loads nothing until played; the poster frame shows when the worker made one. */
export function AttachmentVideo({ attachment, onError }: { attachment: MessageAttachment; onError: () => void }) {
  const t = useT();
  const [failed, setFailed] = useState(false);
  if (failed) {
    return (
      <p role="status" className="rounded-lg border border-dashed border-border p-2 text-sm text-muted">
        {t("desk.media.loadFailed", { kind: mediaKindName(t, "video") })}
      </p>
    );
  }
  return (
    <video
      controls
      preload="none"
      poster={attachment.poster_url}
      src={attachment.url}
      aria-label={t("desk.media.videoLabel")}
      className="block max-h-80 w-72 max-w-full rounded-lg bg-black"
      onError={() => {
        setFailed(true);
        onError();
      }}
    />
  );
}

"use client";

import { useT } from "@/lib/i18n/provider";
import type { Photo } from "../types";

/** One image, a video's poster, or what is happening to it. */
export function PhotoThumb({ photo, label }: { photo?: Photo; label: string }) {
  const t = useT();
  const gone = photo && (photo.status === "failed" || photo.status === "deleted");
  return (
    <span className="flex h-20 w-20 items-center justify-center overflow-hidden rounded-lg border border-border bg-background text-center text-xs text-muted">
      {photo?.url ? (
        // eslint-disable-next-line @next/next/no-img-element -- a short-lived signed URL must not go through the optimizer.
        <img src={photo.url} alt={label} className="h-full w-full object-cover" />
      ) : gone ? (
        t("posts.photos.unavailable")
      ) : photo?.status === "ready" ? (
        t("posts.photos.videoNoPoster")
      ) : (
        t("posts.photos.processing")
      )}
    </span>
  );
}

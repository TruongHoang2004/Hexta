"use client";

import { useState } from "react";
import { useT } from "@/lib/i18n/provider";
import type { MessageAttachment } from "../../services/messaging";
import { mediaKindName } from "../../utils";
import { ImageLightbox } from "./image-lightbox";

/** A lazy thumbnail at the image's aspect ratio; activating it opens the full image in a dialog. */
export function AttachmentImage({ attachment, onError }: { attachment: MessageAttachment; onError: () => void }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [failed, setFailed] = useState(false);
  const thumb = attachment.thumb_url ?? attachment.url ?? "";
  const full = attachment.url ?? thumb;
  const { width, height } = attachment;
  const sized = !!width && !!height && width > 0 && height > 0;
  const fail = () => {
    setFailed(true);
    onError();
  };
  if (failed) {
    return (
      <p role="status" className="rounded-lg border border-dashed border-border p-2 text-sm text-muted">
        {t("desk.media.loadFailed", { kind: mediaKindName(t, "image") })}
      </p>
    );
  }
  return (
    <>
      <button
        type="button"
        aria-label={t("desk.media.openImage")}
        aria-haspopup="dialog"
        className="block max-w-full overflow-hidden rounded-lg border border-border bg-background focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/40"
        onClick={() => setOpen(true)}
      >
        {/* eslint-disable-next-line @next/next/no-img-element -- short-lived presigned URL on an external host */}
        <img
          src={thumb}
          alt={t("desk.media.imageAlt")}
          loading="lazy"
          decoding="async"
          width={sized ? width : undefined}
          height={sized ? height : undefined}
          style={sized ? { aspectRatio: `${width} / ${height}` } : undefined}
          className="block h-auto max-h-80 w-60 max-w-full object-cover"
          onError={fail}
        />
      </button>
      <ImageLightbox
        open={open}
        onOpenChange={setOpen}
        src={full}
        alt={t("desk.media.imageAlt")}
        onError={fail}
      />
    </>
  );
}

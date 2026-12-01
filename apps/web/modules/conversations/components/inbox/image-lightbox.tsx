"use client";

import { Dialog, DialogContent, DialogTitle } from "@hexta/ui";
import { useT } from "@/lib/i18n/provider";

/** The full image in a modal; Escape, the overlay and the close button dismiss it. */
export function ImageLightbox({
  open,
  onOpenChange,
  src,
  alt,
  onError,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  src: string;
  alt: string;
  onError: () => void;
}) {
  const t = useT();
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        closeLabel={t("common.close")}
        aria-describedby={undefined}
        className="w-[min(64rem,calc(100vw-2rem))] p-3 pt-10"
      >
        <DialogTitle className="sr-only">{alt}</DialogTitle>
        {open && (
          // eslint-disable-next-line @next/next/no-img-element -- short-lived presigned URL on an external host
          <img
            src={src}
            alt={alt}
            decoding="async"
            className="mx-auto block h-auto max-h-[80vh] w-auto max-w-full rounded-lg object-contain"
            onError={onError}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

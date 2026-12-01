"use client";

import { Download, FileText } from "lucide-react";
import { useLocale, useT } from "@/lib/i18n/provider";
import type { MessageAttachment } from "../../services/messaging";
import { formatBytes } from "../../utils";

/** A download card with the file name and size; the storage serves the file as an attachment. */
export function AttachmentFile({ attachment }: { attachment: MessageAttachment }) {
  const t = useT();
  const locale = useLocale();
  const name = attachment.filename?.trim() || t("desk.media.fileFallback");
  const size = attachment.size_bytes ? formatBytes(attachment.size_bytes, locale) : "";
  return (
    <a
      href={attachment.url}
      download={attachment.filename || true}
      rel="noreferrer"
      className="flex w-72 max-w-full items-center gap-3 rounded-lg border border-border bg-background px-3 py-2 text-sm hover:bg-primary/5 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/40"
    >
      <FileText aria-hidden="true" className="size-5 shrink-0 text-muted" />
      <span className="flex min-w-0 flex-1 flex-col">
        <span className="truncate font-medium">{name}</span>
        {size && <span className="text-xs text-muted">{size}</span>}
      </span>
      <Download aria-hidden="true" className="size-4 shrink-0 text-muted" />
      <span className="sr-only">{t("desk.media.download")}</span>
    </a>
  );
}

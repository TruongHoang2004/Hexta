"use client";

import { FileText, Film, X } from "lucide-react";
import { useLocale, useT } from "@/lib/i18n/provider";
import type { PendingAttachment } from "../../hooks/use-attachment-uploads";
import { formatBytes } from "../../utils";

/** One file waiting to be sent: preview or icon, name and size, upload status and a remove button. */
export function AttachmentChip({
  item,
  disabled,
  onRemove,
}: {
  item: PendingAttachment;
  disabled: boolean;
  onRemove: () => void;
}) {
  const t = useT();
  const locale = useLocale();
  const preview = item.previewURL ?? item.thumbURL;
  const percent = Math.round(item.progress * 100);
  const status =
    item.status === "uploading"
      ? t("desk.attachments.uploading", { percent })
      : item.status === "processing"
        ? t("desk.attachments.processing")
        : item.status === "ready"
          ? t("desk.attachments.ready")
          : t("desk.attachments.failed");
  const Icon = item.kind === "video" ? Film : FileText;
  return (
    <li
      className={`flex w-64 max-w-full items-start gap-2 rounded-lg border bg-background p-2 text-sm ${
        item.status === "failed" ? "border-error" : "border-border"
      }`}
    >
      {item.kind === "image" && preview ? (
        // eslint-disable-next-line @next/next/no-img-element -- local object URL or short-lived presigned thumbnail
        <img
          src={preview}
          alt={t("desk.attachments.imagePreview", { name: item.name })}
          className="size-10 shrink-0 rounded object-cover"
        />
      ) : (
        <Icon aria-hidden="true" className="mt-1 size-5 shrink-0 text-muted" />
      )}
      <span className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="truncate font-medium" title={item.name}>
          {item.name}
        </span>
        <span className="text-xs text-muted">
          {formatBytes(item.size, locale)} · <span className={item.status === "failed" ? "text-error" : ""}>{status}</span>
        </span>
        {item.status === "uploading" && (
          <span
            role="progressbar"
            aria-label={item.name}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={percent}
            className="block h-1 overflow-hidden rounded bg-border"
          >
            <span className="block h-full bg-primary transition-[width]" style={{ width: `${percent}%` }} />
          </span>
        )}
        {item.error && <span className="text-xs text-error">{item.error}</span>}
      </span>
      <button
        type="button"
        aria-label={t("desk.attachments.remove", { name: item.name })}
        disabled={disabled}
        onClick={onRemove}
        className="shrink-0 rounded p-1 text-muted hover:bg-surface hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/40 disabled:opacity-50"
      >
        <X aria-hidden="true" className="size-4" />
      </button>
    </li>
  );
}

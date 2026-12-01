"use client";

import { useT } from "@/lib/i18n/provider";
import type { PendingAttachment } from "../../hooks/use-attachment-uploads";
import { AttachmentChip } from "./attachment-chip";

/** Files waiting to be sent with the reply, and why picked files were not added. */
export function ComposerAttachments({
  items,
  notices,
  ready,
  disabled,
  onRemove,
}: {
  items: PendingAttachment[];
  notices: string[];
  ready: boolean;
  disabled: boolean;
  onRemove: (id: string) => void;
}) {
  const t = useT();
  if (!items.length && !notices.length) return null;
  return (
    <div className="space-y-2">
      {items.length > 0 && (
        <ul aria-label={t("desk.attachments.listLabel")} className="flex flex-wrap gap-2">
          {items.map((item) => (
            <AttachmentChip key={item.id} item={item} disabled={disabled} onRemove={() => onRemove(item.id)} />
          ))}
        </ul>
      )}
      <div role="status" className="space-y-1 text-xs">
        {notices.map((notice, index) => (
          <p key={index} className="text-error">
            {notice}
          </p>
        ))}
        {items.length > 0 && !ready && <p className="text-muted">{t("desk.attachments.blocked")}</p>}
      </div>
    </div>
  );
}

"use client";

import { useState, type DragEvent } from "react";
import { Textarea } from "@hexta/ui";
import { buttonClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { platformLabel, type ChannelPlatform } from "@/modules/settings";
import type { AttachmentUploads } from "../../hooks/use-attachment-uploads";
import { maxAttachments } from "../../services/attachments";
import { AttachButton } from "./attach-button";
import { ComposerAttachments } from "./composer-attachments";

const hasFiles = (event: DragEvent) => Array.from(event.dataTransfer.types).includes("Files");

/**
 * Reply box. Shows why it is locked when the viewer cannot reply. On a real channel, files can be attached with the
 * button, dropped onto the box or pasted; Send waits until every attachment is ready.
 */
export function ReplyComposer({
  platform,
  body,
  onBodyChange,
  canReply,
  readOnlyReason,
  busy,
  uncertain,
  attachments,
  onSubmit,
}: {
  platform: ChannelPlatform | null;
  body: string;
  onBodyChange: (value: string) => void;
  canReply: boolean;
  readOnlyReason: string;
  busy: boolean;
  uncertain: boolean;
  /** Staff attachments; null where they cannot be sent (simulated conversations). */
  attachments: AttachmentUploads | null;
  onSubmit: () => void;
}) {
  const t = useT();
  const [dragging, setDragging] = useState(false);
  const channel = platform ? platformLabel[platform] : "";
  const placeholder = !canReply
    ? t("desk.composer.placeholderLocked")
    : platform
      ? t("desk.composer.placeholderChannel", { channel })
      : t("desk.composer.placeholderSimulated");
  const submitLabel = uncertain
    ? platform
      ? t("desk.composer.retrySend")
      : t("desk.composer.retrySave")
    : platform
      ? t("desk.composer.send", { channel })
      : t("desk.composer.saveSimulated");
  // Attachments are part of a pending (uncertain) send, so they stay as they are until it is retried.
  const locked = busy || uncertain || !canReply;
  const canAttach = !!attachments && !locked;
  const files = attachments?.items.length ?? 0;
  const hint =
    platform === "telegram"
      ? t("desk.attachments.limitHintTelegram", { max: maxAttachments })
      : t("desk.attachments.limitHint", { max: maxAttachments });
  const take = (picked: File[]) => {
    if (canAttach && picked.length) attachments.add(picked);
  };
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        onSubmit();
      }}
      onDragOver={(event) => {
        if (!canAttach || !hasFiles(event)) return;
        event.preventDefault();
        setDragging(true);
      }}
      onDragLeave={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDragging(false);
      }}
      onDrop={(event) => {
        if (!hasFiles(event)) return;
        event.preventDefault();
        setDragging(false);
        take(Array.from(event.dataTransfer.files));
      }}
      className={`space-y-2 border-t p-4 ${dragging ? "border-primary bg-primary/5" : "border-border"}`}
    >
      {readOnlyReason && (
        <p role="status" className="rounded-lg border border-border bg-background p-2 text-sm">
          {readOnlyReason}
        </p>
      )}
      {dragging && (
        <p role="status" className="text-sm text-primary">
          {t("desk.attachments.dropHint")}
        </p>
      )}
      {attachments && (
        <ComposerAttachments
          items={attachments.items}
          notices={attachments.notices}
          ready={attachments.ready}
          disabled={busy || uncertain}
          onRemove={attachments.remove}
        />
      )}
      <label className="block text-sm">
        <span className="sr-only">{t("desk.composer.label")}</span>
        <Textarea
          rows={3}
          maxLength={platform ? 2000 : 4000}
          value={body}
          disabled={locked}
          onChange={(e) => onBodyChange(e.target.value)}
          onPaste={(event) => {
            const pasted = Array.from(event.clipboardData.files);
            if (!canAttach || !pasted.length) return;
            event.preventDefault();
            take(pasted);
          }}
          placeholder={placeholder}
        />
      </label>
      <div className="flex items-center justify-end gap-2">
        {attachments && (
          <>
            <p className="mr-auto text-xs text-muted">{hint}</p>
            <AttachButton disabled={!canAttach || attachments.full} hint={hint} onFiles={take} />
          </>
        )}
        <button
          className={buttonClass}
          disabled={busy || !canReply || (!body.trim() && !files) || (!!attachments && !attachments.ready)}
        >
          {submitLabel}
        </button>
      </div>
    </form>
  );
}

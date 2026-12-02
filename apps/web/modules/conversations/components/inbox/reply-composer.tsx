"use client";

import { useLayoutEffect, useRef, useState, type DragEvent, type ReactNode } from "react";
import { Lock, SendHorizontal } from "lucide-react";
import { buttonVariants } from "@hexta/ui";
import { useT } from "@/lib/i18n/provider";
import { platformLabel, type ChannelPlatform } from "@/modules/settings";
import type { AttachmentUploads } from "../../hooks/use-attachment-uploads";
import { maxAttachments } from "../../services/attachments";
import { AttachButton } from "./attach-button";
import { ComposerAttachments } from "./composer-attachments";

const hasFiles = (event: DragEvent) => Array.from(event.dataTransfer.types).includes("Files");
const MAX_INPUT_PX = 160;

/**
 * Chat-style reply bar pinned under the history: attach, a growing message field and a send button. Enter sends and
 * Shift+Enter adds a line. Files can also be dropped onto the bar or pasted; Send waits until every attachment is
 * ready. When the viewer cannot reply the bar is replaced by the reason and, when given, the action that unlocks it.
 */
export function ReplyComposer({
  platform,
  body,
  onBodyChange,
  canReply,
  readOnlyReason,
  lockedAction,
  tools,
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
  /** Shown next to the reason when replies are locked, e.g. the claim button. */
  lockedAction?: ReactNode;
  /** Extra buttons beside attach, such as the quick reply picker. */
  tools?: ReactNode;
  busy: boolean;
  uncertain: boolean;
  /** Staff attachments; null where they cannot be sent (simulated conversations). */
  attachments: AttachmentUploads | null;
  onSubmit: () => void;
}) {
  const t = useT();
  const [dragging, setDragging] = useState(false);
  const input = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    const element = input.current;
    if (!element) return;
    element.style.height = "auto";
    element.style.height = `${Math.min(element.scrollHeight, MAX_INPUT_PX)}px`;
  }, [body]);

  if (!canReply) {
    return (
      <div role="status" className="flex flex-wrap items-center gap-3 border-t border-border bg-background/60 px-4 py-3">
        <Lock aria-hidden="true" className="size-4 shrink-0 text-muted" />
        <p className="min-w-0 flex-1 text-sm text-muted">{readOnlyReason || t("desk.composer.placeholderLocked")}</p>
        {lockedAction}
      </div>
    );
  }

  const channel = platform ? platformLabel[platform] : "";
  const placeholder = platform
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
  const locked = busy || uncertain;
  const canAttach = !!attachments && !locked;
  const files = attachments?.items.length ?? 0;
  const canSend = !busy && (!!body.trim() || files > 0) && (!attachments || attachments.ready);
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
        if (canSend) onSubmit();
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
      className={`space-y-2 border-t px-2 pt-2 pb-[max(0.5rem,env(safe-area-inset-bottom))] sm:px-3 ${
        dragging ? "border-primary bg-primary/5" : "border-border bg-surface"
      }`}
    >
      {dragging && (
        <p role="status" className="px-1 text-sm text-primary">
          {t("desk.attachments.dropHint")}
        </p>
      )}
      {attachments && (
        <ComposerAttachments
          items={attachments.items}
          notices={attachments.notices}
          ready={attachments.ready}
          disabled={locked}
          onRemove={attachments.remove}
        />
      )}
      <div className="flex items-end gap-1.5">
        {attachments && <AttachButton disabled={!canAttach || attachments.full} hint={hint} onFiles={take} />}
        {tools}
        <label className="min-w-0 flex-1">
          <span className="sr-only">{t("desk.composer.label")}</span>
          <textarea
            ref={input}
            rows={1}
            maxLength={platform ? 2000 : 4000}
            value={body}
            disabled={locked}
            onChange={(event) => onBodyChange(event.target.value)}
            onKeyDown={(event) => {
              // IME composition (Vietnamese Telex, etc.) also uses Enter; never send mid-composition.
              if (event.key !== "Enter" || event.shiftKey || event.nativeEvent.isComposing) return;
              event.preventDefault();
              event.currentTarget.form?.requestSubmit();
            }}
            onPaste={(event) => {
              const pasted = Array.from(event.clipboardData.files);
              if (!canAttach || !pasted.length) return;
              event.preventDefault();
              take(pasted);
            }}
            placeholder={placeholder}
            aria-describedby="composer-hint"
            className="block max-h-40 min-h-10 w-full resize-none rounded-2xl border border-border bg-background px-4 py-2 text-sm leading-6 placeholder:text-muted focus-visible:border-primary focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-primary disabled:opacity-60"
          />
        </label>
        <button
          className={`${buttonVariants({ size: "icon" })} size-10 shrink-0 rounded-full`}
          aria-label={submitLabel}
          title={submitLabel}
          disabled={!canSend}
        >
          <SendHorizontal aria-hidden="true" className="size-5" />
        </button>
      </div>
      <p id="composer-hint" className="hidden px-1 text-xs text-muted sm:block">
        {t("desk.composer.keyHint")}
        {attachments ? ` · ${hint}` : ""}
      </p>
    </form>
  );
}

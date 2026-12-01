"use client";

import { useRef } from "react";
import { Paperclip } from "lucide-react";
import { secondaryClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";

/** Opens the file picker; the chosen files go to `onFiles`. */
export function AttachButton({
  disabled,
  hint,
  onFiles,
}: {
  disabled: boolean;
  hint: string;
  onFiles: (files: File[]) => void;
}) {
  const t = useT();
  const input = useRef<HTMLInputElement>(null);
  return (
    <>
      <input
        ref={input}
        type="file"
        multiple
        hidden
        tabIndex={-1}
        onChange={(event) => {
          const files = Array.from(event.target.files ?? []);
          // Reset so picking the same file again still fires a change.
          event.target.value = "";
          onFiles(files);
        }}
      />
      <button
        type="button"
        className={`${secondaryClass} gap-2`}
        aria-label={t("desk.attachments.attach")}
        title={hint}
        disabled={disabled}
        onClick={() => input.current?.click()}
      >
        <Paperclip aria-hidden="true" className="size-4" />
      </button>
    </>
  );
}

"use client";

import { useEffect, useRef, useState } from "react";
import { Input } from "@hexta/ui";
import { Field, Notice, secondaryClass } from "@/components/primitives";
import { useErrorText } from "@/lib/errors";
import { useLocale, useT } from "@/lib/i18n/provider";
import { publishingPosts } from "../services/posts";

interface Props {
  tenantID: string;
  /** What is already written; the suggestion can improve it. */
  draft: string;
  onUse: (text: string) => void;
}

/** Asks AI for post text and shows it beside the draft; nothing is replaced until the person says so. */
export function CaptionAssistant({ tenantID, draft, onUse }: Props) {
  const t = useT();
  const locale = useLocale();
  const errorText = useErrorText();
  const [open, setOpen] = useState(false);
  const [brief, setBrief] = useState("");
  const [suggestion, setSuggestion] = useState<{ text: string; simulated: boolean } | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const abort = useRef<AbortController | null>(null);
  useEffect(() => () => abort.current?.abort(), []);

  async function write() {
    abort.current?.abort();
    const current = (abort.current = new AbortController());
    setBusy(true);
    setError("");
    setSuggestion(null);
    try {
      const result = await publishingPosts.caption(tenantID, { brief: brief.trim(), draft: draft.slice(0, 4000), language: locale }, current.signal);
      if (!current.signal.aborted) setSuggestion(result);
    } catch (err) {
      if (!current.signal.aborted) setError(errorText(err));
    } finally {
      if (!current.signal.aborted) setBusy(false);
    }
  }

  if (!open) {
    return (
      <button type="button" className={secondaryClass} onClick={() => setOpen(true)}>
        {t("posts.caption.open")}
      </button>
    );
  }
  return (
    <div className="space-y-2 rounded-lg border border-border p-3">
      <Field title={t("posts.caption.brief")}>
        <Input
          value={brief}
          maxLength={2000}
          onChange={(event) => setBrief(event.target.value)}
          onKeyDown={(event) => {
            // Enter asks for a suggestion instead of submitting the post.
            if (event.key !== "Enter") return;
            event.preventDefault();
            if (!busy && (brief.trim() || draft.trim())) void write();
          }}
        />
      </Field>
      <div className="flex flex-wrap gap-2">
        <button type="button" className={secondaryClass} disabled={busy || !(brief.trim() || draft.trim())} onClick={() => void write()}>
          {busy ? t("posts.caption.writing") : t("posts.caption.write")}
        </button>
        <button type="button" className={secondaryClass} onClick={() => setOpen(false)}>
          {t("posts.caption.close")}
        </button>
      </div>
      <Notice error={error} />
      {suggestion && (
        <div role="status" className="space-y-2 text-sm">
          <p className="whitespace-pre-wrap break-words rounded-lg bg-background p-3">{suggestion.text}</p>
          <p className="text-xs text-muted">{suggestion.simulated ? t("posts.caption.simulated") : t("posts.caption.check")}</p>
          <button
            type="button"
            className={secondaryClass}
            onClick={() => {
              onUse(suggestion.text);
              setSuggestion(null);
            }}
          >
            {draft.trim() ? t("posts.caption.replace") : t("posts.caption.use")}
          </button>
        </div>
      )}
    </div>
  );
}

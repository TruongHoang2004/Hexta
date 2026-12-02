"use client";

import { Button, Input, Textarea } from "@hexta/ui";
import { Field } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { quickReplyLimits, type QuickReplyInput } from "../types";

interface Props {
  creating: boolean;
  form: QuickReplyInput;
  valid: boolean;
  busy: boolean;
  onChange: (patch: Partial<QuickReplyInput>) => void;
  onSave: () => void;
  onCancel: () => void;
}

/** Owner form for a new or edited quick reply: a short name to find it by and the text inserted into the reply box. */
export function QuickReplyForm({ creating, form, valid, busy, onChange, onSave, onCancel }: Props) {
  const t = useT();
  return (
    <form
      aria-labelledby="quick-reply-form"
      className="space-y-4 rounded-xl border border-border bg-surface p-5"
      onSubmit={(event) => {
        event.preventDefault();
        if (valid) onSave();
      }}
    >
      <h3 id="quick-reply-form" className="font-semibold">
        {creating ? t("quickReplies.form.createTitle") : t("quickReplies.form.editTitle")}
      </h3>
      <Field title={t("quickReplies.form.title")}>
        <Input
          value={form.title}
          maxLength={quickReplyLimits.title}
          disabled={busy}
          required
          placeholder={t("quickReplies.form.titlePlaceholder")}
          onChange={(event) => onChange({ title: event.target.value })}
        />
      </Field>
      <Field title={t("quickReplies.form.body")}>
        <Textarea
          className="min-h-32"
          value={form.body}
          maxLength={quickReplyLimits.body}
          disabled={busy}
          required
          placeholder={t("quickReplies.form.bodyPlaceholder")}
          aria-describedby="quick-reply-body-hint"
          onChange={(event) => onChange({ body: event.target.value })}
        />
        <span id="quick-reply-body-hint" className="block text-xs font-normal text-muted">
          {t("quickReplies.form.bodyHint", { count: form.body.length, max: quickReplyLimits.body })}
        </span>
      </Field>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" disabled={busy || !valid}>
          {busy ? t("quickReplies.form.saving") : t("common.save")}
        </Button>
        <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>
          {t("common.cancel")}
        </Button>
      </div>
    </form>
  );
}

"use client";

import { useEffect } from "react";
import { Checkbox, Input, Textarea } from "@hexta/ui";
import { Field, secondaryClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { usePhotoUploads } from "../hooks/use-photo-uploads";
import type { BulkDraft } from "../types";
import { maxPostText } from "../utils";
import { PhotoPicker } from "./photo-picker";

interface Props {
  tenantID: string;
  number: number;
  draft: BulkDraft;
  onChange: (change: Partial<BulkDraft>) => void;
  onRemove?: () => void;
}

/** One post of a bulk request. */
export function BulkItemRow({ tenantID, number, draft, onChange, onRemove }: Props) {
  const t = useT();
  const uploads = usePhotoUploads(tenantID, draft.media_ids, draft.video);
  const hasMedia = uploads.ids.length + uploads.uploading > 0;
  const media = uploads.ids.join(",");
  const { video, ready } = uploads;
  // Report the row's media up whenever it changes.
  useEffect(() => {
    onChange({ media_ids: media ? media.split(",") : [], video, ready });
    // onChange is recreated on every render; the values decide.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [media, video, ready]);
  return (
    <fieldset className="space-y-3 rounded-xl border border-border bg-surface p-4">
      <legend className="px-1 text-sm font-semibold">{t("posts.bulk.item", { number })}</legend>
      <Field title={t("posts.content")}>
        <Textarea rows={3} value={draft.content} maxLength={maxPostText} onChange={(event) => onChange({ content: event.target.value })} />
      </Field>
      <div className="grid gap-3 md:grid-cols-2">
        <Field title={t("posts.link")}>
          <Input type="url" placeholder="https://" maxLength={2048} value={draft.link_url} disabled={hasMedia && !draft.link_url} onChange={(event) => onChange({ link_url: event.target.value })} />
        </Field>
        <Field title={t("posts.bulk.fixed")}>
          <Input type="datetime-local" value={draft.scheduled_at ?? ""} onChange={(event) => onChange({ scheduled_at: event.target.value || undefined })} />
        </Field>
      </div>
      <PhotoPicker uploads={uploads} disabled={!!draft.link_url.trim()} />
      {uploads.video && (
        <label className="flex items-center gap-2 text-sm">
          <Checkbox checked={draft.reel} onCheckedChange={(next) => onChange({ reel: next === true })} />
          {t("posts.photos.reel")}
        </label>
      )}
      {hasMedia && draft.link_url.trim() && <p className="text-sm text-error">{t("posts.photos.noLink")}</p>}
      {onRemove && (
        <button type="button" className={secondaryClass} onClick={onRemove}>
          {t("posts.bulk.remove", { number })}
        </button>
      )}
    </fieldset>
  );
}

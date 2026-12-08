"use client";

import { useState } from "react";
import { Checkbox, Input, Textarea } from "@hexta/ui";
import { Field, Picker, buttonClass, secondaryClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { usePhotoUploads } from "../hooks/use-photo-uploads";
import type { ChannelAccess, LibraryInput, LibraryItem } from "../types";
import { maxPostText } from "../utils";
import { PhotoPicker } from "./photo-picker";

interface Props {
  tenantID: string;
  channels: ChannelAccess[];
  item?: LibraryItem;
  busy: boolean;
  onSave: (input: LibraryInput) => void;
  onCancel: () => void;
}

/** Writes or edits one reusable item. */
export function LibraryEditor({ tenantID, channels, item, busy, onSave, onCancel }: Props) {
  const t = useT();
  const [title, setTitle] = useState(item?.title ?? "");
  const [channel, setChannel] = useState(item?.channel_id ?? "");
  const [content, setContent] = useState(item?.content ?? "");
  const [link, setLink] = useState(item?.link_url ?? "");
  const [reel, setReel] = useState(item?.reel ?? false);
  const uploads = usePhotoUploads(tenantID, item?.media_ids ?? [], item?.media_kind === "video");
  const hasMedia = uploads.ids.length + uploads.uploading > 0;
  const ready = (content.trim() || link.trim() || uploads.ids.length > 0) && uploads.ready && !(hasMedia && link.trim());
  const options = [
    { value: "", label: t("posts.library.anyChannel") },
    ...channels.filter((c) => c.can_create).map((c) => ({ value: c.channel_id, label: c.name || c.channel_id })),
  ];
  return (
    <form
      className="space-y-4 rounded-xl border border-border bg-surface p-5"
      aria-label={item ? t("posts.library.editTitle") : t("posts.library.newTitle")}
      onSubmit={(event) => {
        event.preventDefault();
        onSave({
          title,
          channel_id: channel,
          content,
          link_url: link.trim(),
          media_ids: uploads.ids,
          reel: uploads.video && reel,
        });
      }}
    >
      <h2 className="font-semibold">{item ? t("posts.library.editTitle") : t("posts.library.newTitle")}</h2>
      <Field title={t("posts.library.name")}>
        <Input value={title} maxLength={255} onChange={(event) => setTitle(event.target.value)} />
      </Field>
      <div className="space-y-1.5 text-sm font-medium">
        <span>{t("posts.library.channel")}</span>
        <Picker className="w-64" aria-label={t("posts.library.channel")} options={options} value={channel} onChange={setChannel} />
      </div>
      <Field title={t("posts.content")}>
        <Textarea rows={5} value={content} maxLength={maxPostText} onChange={(event) => setContent(event.target.value)} />
      </Field>
      <PhotoPicker uploads={uploads} disabled={!!link.trim()} />
      {uploads.video && (
        <label className="flex items-center gap-2 text-sm">
          <Checkbox checked={reel} onCheckedChange={(next) => setReel(next === true)} />
          {t("posts.photos.reel")}
        </label>
      )}
      {hasMedia && link.trim() && <p className="text-sm text-error">{t("posts.photos.noLink")}</p>}
      <Field title={t("posts.link")}>
        <Input type="url" value={link} maxLength={2048} placeholder="https://" disabled={hasMedia && !link} onChange={(event) => setLink(event.target.value)} />
      </Field>
      <div className="flex flex-wrap gap-2">
        <button className={buttonClass} disabled={busy || !ready}>
          {t("posts.library.save")}
        </button>
        <button type="button" className={secondaryClass} disabled={busy} onClick={onCancel}>
          {t("common.cancel")}
        </button>
      </div>
    </form>
  );
}

"use client";

import { useRef, useState } from "react";
import { Checkbox, Input, Textarea } from "@hexta/ui";
import { Field, SegmentedFilter, buttonClass, secondaryClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { usePhotoUploads } from "../hooks/use-photo-uploads";
import type { ChannelAccess, LibraryItem, NewPost, Post, PostEdit } from "../types";
import { maxPostText, toLocalInput } from "../utils";
import { CaptionAssistant } from "./caption-assistant";
import { PhotoPicker } from "./photo-picker";

type When = "now" | "later" | "draft";

interface Props {
  tenantID: string;
  channels: ChannelAccess[];
  /** Set when editing; a post keeps its channel. */
  post?: Post;
  /** A library item a new post starts from; the post gets its own copy. */
  template?: LibraryItem;
  /** Preselected time of a new post. */
  at?: Date;
  busy: boolean;
  onCreate: (input: NewPost) => void;
  onEdit: (input: PostEdit) => void;
  onCancel: () => void;
}

/** Writes one post for one or more channels, or edits an existing one. */
export function PostComposer({ tenantID, channels, post, template, at, busy, onCreate, onEdit, onCancel }: Props) {
  const t = useT();
  const writable = channels.filter((c) => c.can_create);
  const initialTime = post?.scheduled_at ? new Date(post.scheduled_at) : at;
  const source = post ?? template;
  const preferred = writable.find((c) => c.channel_id === template?.channel_id) ?? (writable.length === 1 ? writable[0] : undefined);
  const [chosen, setChosen] = useState<string[]>(preferred ? [preferred.channel_id] : []);
  const [content, setContent] = useState(source?.content ?? "");
  const [link, setLink] = useState(source?.link_url ?? "");
  const [archive, setArchive] = useState(false);
  // Archiving needs the right to edit the item.
  const mayArchive = !!template && (!template.channel_id || writable.some((c) => c.channel_id === template.channel_id));
  const [when, setWhen] = useState<When>(initialTime ? "later" : post ? "draft" : "now");
  const [time, setTime] = useState(initialTime ? toLocalInput(initialTime) : "");
  const uploads = usePhotoUploads(tenantID, source?.media_ids ?? [], source?.media_kind === "video");
  const [reel, setReel] = useState(source?.reel ?? false);
  const hasPhotos = uploads.ids.length + uploads.uploading > 0;
  // Repeating an unchanged request reuses its key, so a lost response cannot create the posts twice.
  const request = useRef({ body: "", id: "" });

  const picked = writable.filter((c) => (post ? c.channel_id === post.channel_id : chosen.includes(c.channel_id)));
  const needsApproval = when !== "draft" && picked.some((c) => !c.can_publish_directly);
  // A waiting or scheduled post cannot lose its time.
  const timed = post?.status === "scheduled" || post?.status === "pending_approval";
  const options: { value: When; label: string }[] = [
    ...(post ? [] : [{ value: "now" as const, label: t("posts.when.now") }]),
    { value: "later", label: t("posts.when.later") },
    ...(timed ? [] : [{ value: "draft" as const, label: t("posts.when.draft") }]),
  ];
  const scheduledAt = when === "later" && time ? new Date(time).toISOString() : undefined;
  const ready =
    (content.trim() || link.trim() || uploads.ids.length > 0) &&
    uploads.ready &&
    !(hasPhotos && link.trim()) &&
    picked.length > 0 &&
    (when !== "later" || !!time);

  function submit() {
    const body = { content, link_url: link.trim(), media_ids: uploads.ids, reel: uploads.video && reel, scheduled_at: scheduledAt };
    if (post) return onEdit(body);
    const input = {
      ...body,
      channel_ids: picked.map((c) => c.channel_id),
      intent: when === "draft" ? ("draft" as const) : ("schedule" as const),
      publish_now: when === "now",
      library_item_id: template?.id,
      archive_item: mayArchive && archive,
    };
    const signature = JSON.stringify(input);
    if (request.current.body !== signature) request.current = { body: signature, id: crypto.randomUUID() };
    onCreate({ ...input, client_request_id: request.current.id });
  }

  return (
    <form
      className="space-y-4 rounded-xl border border-border bg-surface p-5"
      aria-label={post ? t("posts.editTitle") : t("posts.newTitle")}
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <h2 className="font-semibold">{post ? t("posts.editTitle") : t("posts.newTitle")}</h2>
      {!post && (
        <fieldset className="space-y-2">
          <legend className="text-sm font-medium">{t("posts.channels")}</legend>
          {writable.map((channel) => (
            <label key={channel.channel_id} className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={chosen.includes(channel.channel_id)}
                onCheckedChange={(next) =>
                  setChosen((current) =>
                    next === true ? [...current, channel.channel_id] : current.filter((id) => id !== channel.channel_id),
                  )
                }
              />
              {channel.name || channel.channel_id}
            </label>
          ))}
        </fieldset>
      )}
      <Field title={t("posts.content")}>
        <Textarea rows={6} value={content} maxLength={maxPostText} onChange={(event) => setContent(event.target.value)} />
      </Field>
      <CaptionAssistant tenantID={tenantID} draft={content} onUse={(text) => setContent(text.slice(0, maxPostText))} />
      <PhotoPicker uploads={uploads} disabled={!!link.trim()} />
      {uploads.video && (
        <label className="flex items-center gap-2 text-sm">
          <Checkbox checked={reel} onCheckedChange={(next) => setReel(next === true)} />
          {t("posts.photos.reel")}
        </label>
      )}
      {hasPhotos && link.trim() && <p className="text-sm text-error">{t("posts.photos.noLink")}</p>}
      <Field title={t("posts.link")}>
        <Input type="url" value={link} maxLength={2048} placeholder="https://" disabled={hasPhotos && !link} onChange={(event) => setLink(event.target.value)} />
      </Field>
      <div className="flex flex-wrap items-end gap-3">
        <SegmentedFilter label={t("posts.whenLabel")} options={options} value={when} onChange={setWhen} />
        {when === "later" && (
          <Field title={t("posts.time", { zone: Intl.DateTimeFormat().resolvedOptions().timeZone })}>
            <Input type="datetime-local" required value={time} onChange={(event) => setTime(event.target.value)} />
          </Field>
        )}
      </div>
      {mayArchive && when !== "draft" && (
        <label className="flex items-center gap-2 text-sm">
          <Checkbox checked={archive} onCheckedChange={(next) => setArchive(next === true)} />
          {t("posts.library.archiveAfter")}
        </label>
      )}
      {needsApproval && <p className="text-sm text-muted">{t("posts.needsApproval")}</p>}
      <div className="flex flex-wrap gap-2">
        <button className={buttonClass} disabled={busy || !ready}>
          {post ? t("posts.save") : needsApproval ? t("posts.submitFor") : t(`posts.create.${when}`)}
        </button>
        <button type="button" className={secondaryClass} disabled={busy} onClick={onCancel}>
          {t("common.cancel")}
        </button>
      </div>
    </form>
  );
}

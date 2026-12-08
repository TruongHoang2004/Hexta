"use client";

import { useRef, useState } from "react";
import { useErrorText } from "@/lib/errors";
import { publishingPosts } from "../services/posts";
import type { BulkDraft, BulkRequest, LibraryItem, PlannedTime, SchedulePlan } from "../types";
import { dayKey } from "../utils";

export const emptyDraft = (item?: LibraryItem): BulkDraft => ({
  key: crypto.randomUUID(),
  content: item?.content ?? "",
  link_url: item?.link_url ?? "",
  media_ids: item?.media_ids ?? [],
  reel: item?.reel ?? false,
  video: item?.media_kind === "video",
  library_item_id: item?.id,
  ready: !item?.media_ids?.length,
});

const filled = (d: BulkDraft) => !!(d.content.trim() || d.link_url.trim() || d.media_ids.length);

/** The whole bulk request being written, its preview and its submission. */
export function useBulkForm(tenantID: string) {
  const errorText = useErrorText();
  const [channels, setChannels] = useState<string[]>([]);
  const [drafts, setDrafts] = useState<BulkDraft[]>(() => [emptyDraft()]);
  const [plan, setPlan] = useState<SchedulePlan>(() => ({
    start_date: dayKey(new Date()),
    timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
    time_slots: ["09:00"],
    weekdays: [],
    min_gap_minutes: 30,
    avoid_conflicts: true,
  }));
  const [times, setTimes] = useState("09:00");
  const [asDraft, setAsDraft] = useState(false);
  const [preview, setPreview] = useState<{ body: string; items: PlannedTime[] } | null>(null);
  const [error, setError] = useState("");
  const [created, setCreated] = useState(0);
  const [busy, setBusy] = useState(false);
  // Repeating an unchanged request reuses its key, so a lost response cannot create the posts twice.
  const request = useRef({ body: "", id: "" });

  const items = drafts.filter(filled);
  const input: BulkRequest = {
    channel_ids: channels,
    items: items.map((d) => ({
      content: d.content,
      link_url: d.link_url.trim(),
      media_ids: d.media_ids,
      reel: d.video && d.reel,
      library_item_id: d.library_item_id,
      scheduled_at: d.scheduled_at ? new Date(d.scheduled_at).toISOString() : undefined,
    })),
    plan: { ...plan, time_slots: times.split(",").map((s) => s.trim()).filter(Boolean) },
    intent: asDraft ? "draft" : "schedule",
  };
  const body = JSON.stringify(input);
  const ready = channels.length > 0 && items.length > 0 && items.every((d) => d.ready);

  async function run(work: () => Promise<void>) {
    setBusy(true);
    setError("");
    setCreated(0);
    try {
      await work();
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  }

  return {
    channels,
    setChannels,
    drafts,
    setDrafts,
    plan,
    setPlan,
    times,
    setTimes,
    asDraft,
    setAsDraft,
    error,
    created,
    busy,
    ready,
    // A preview is only shown while it still matches what would be sent.
    preview: preview?.body === body ? preview.items : null,
    items,
    total: items.length * channels.length,
    showPreview: () => run(async () => setPreview({ body, items: await publishingPosts.previewBulk(tenantID, input) })),
    submit: () =>
      run(async () => {
        if (request.current.body !== body) request.current = { body, id: crypto.randomUUID() };
        setCreated(await publishingPosts.createBulk(tenantID, { ...input, client_request_id: request.current.id }));
        setDrafts([emptyDraft()]);
        setPreview(null);
      }),
  };
}

"use client";

import { Checkbox } from "@hexta/ui";
import { Notice, Picker, buttonClass, secondaryClass } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { emptyDraft, useBulkForm } from "../hooks/use-bulk-form";
import { useLibrary } from "../hooks/use-library";
import { usePublishingAccess } from "../hooks/use-publishing-access";
import type { BulkDraft } from "../types";
import { BulkItemRow } from "./bulk-item-row";
import { BulkPlan } from "./bulk-plan";
import { BulkPreview } from "./bulk-preview";

const maxItems = 100;

/** Many posts at once, spread over times of day. */
export function BulkScreen() {
  const { tenant } = useWorkspace();
  const t = useT();
  const tenantID = tenant?.id ?? "";
  const access = usePublishingAccess(tenantID);
  const writable = (access.channels ?? []).filter((c) => c.can_create);
  const library = useLibrary(tenantID, false, "");
  const form = useBulkForm(tenantID);
  const change = (key: string, update: Partial<BulkDraft>) =>
    form.setDrafts((current) => current.map((d) => (d.key === key ? { ...d, ...update } : d)));
  /** Replaces the untouched first row instead of leaving it empty. */
  const append = (draft: BulkDraft) =>
    form.setDrafts((current) =>
      current.length === 1 && !current[0].content && !current[0].link_url && !current[0].media_ids.length ? [draft] : [...current, draft],
    );

  return (
    <div className="space-y-4">
      <h1 className="text-2xl font-semibold">{t("posts.bulk.title")}</h1>
      <p className="text-sm text-muted">{t("posts.bulk.limit")}</p>
      <Notice error={access.error || form.error} success={form.created ? t("posts.bulk.done", { count: form.created }) : ""} />
      {access.channels && !writable.length && <p className="text-sm text-muted">{t("posts.noChannels")}</p>}
      <fieldset className="space-y-2 rounded-xl border border-border bg-surface p-4">
        <legend className="px-1 text-sm font-semibold">{t("posts.bulk.channels")}</legend>
        {writable.map((channel) => (
          <label key={channel.channel_id} className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={form.channels.includes(channel.channel_id)}
              onCheckedChange={(next) =>
                form.setChannels((current) => (next === true ? [...current, channel.channel_id] : current.filter((id) => id !== channel.channel_id)))
              }
            />
            {channel.name || channel.channel_id}
          </label>
        ))}
      </fieldset>
      <BulkPlan plan={form.plan} times={form.times} onPlan={form.setPlan} onTimes={form.setTimes} />
      {form.drafts.map((draft, index) => (
        <BulkItemRow
          key={draft.key}
          tenantID={tenantID}
          number={index + 1}
          draft={draft}
          onChange={(update) => change(draft.key, update)}
          onRemove={form.drafts.length > 1 ? () => form.setDrafts((current) => current.filter((d) => d.key !== draft.key)) : undefined}
        />
      ))}
      <div className="flex flex-wrap items-center gap-2">
        <button type="button" className={secondaryClass} disabled={form.drafts.length >= maxItems} onClick={() => form.setDrafts((c) => [...c, emptyDraft()])}>
          {t("posts.bulk.add")}
        </button>
        {!!library.items?.length && (
          <Picker
            className="w-64"
            aria-label={t("posts.bulk.fromLibrary")}
            options={[
              { value: "", label: t("posts.bulk.fromLibrary") },
              ...library.items.map((item) => ({ value: item.id, label: item.title || item.content.slice(0, 40) || t("posts.library.untitled") })),
            ]}
            value=""
            onChange={(id) => {
              const item = library.items?.find((row) => row.id === id);
              if (item && form.drafts.length < maxItems) append(emptyDraft(item));
            }}
          />
        )}
      </div>
      <label className="flex items-center gap-2 text-sm">
        <Checkbox checked={form.asDraft} onCheckedChange={(next) => form.setAsDraft(next === true)} />
        {t("posts.bulk.draft")}
      </label>
      {form.preview && <BulkPreview times={form.preview} items={form.items} />}
      <div className="flex flex-wrap gap-2">
        <button type="button" className={secondaryClass} disabled={form.busy || !form.ready} onClick={() => void form.showPreview()}>
          {t("posts.bulk.preview")}
        </button>
        {/* Creating needs a preview of exactly this request. */}
        <button type="button" className={buttonClass} disabled={form.busy || !form.preview} onClick={() => void form.submit()}>
          {t("posts.bulk.create", { count: form.total })}
        </button>
      </div>
    </div>
  );
}

"use client";

import { useState } from "react";
import { Input } from "@hexta/ui";
import { ConfirmDialog, EmptyState, Notice, SegmentedFilter, buttonClass } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { useLibrary } from "../hooks/use-library";
import { usePhotos } from "../hooks/use-photos";
import { usePublishingAccess } from "../hooks/use-publishing-access";
import { publishingLibrary } from "../services/library";
import { publishingPosts } from "../services/posts";
import type { LibraryItem } from "../types";
import { LibraryCard } from "./library-card";
import { LibraryEditor } from "./library-editor";
import { PostComposer } from "./post-composer";

type View = "active" | "archived";
/** The open form: writing an item, or making posts from one. */
type Open = { mode: "edit"; item?: LibraryItem } | { mode: "use"; item: LibraryItem } | null;

/** Reusable content: save it once, make posts from it. */
export function LibraryScreen() {
  const { tenant } = useWorkspace();
  const t = useT();
  const tenantID = tenant?.id ?? "";
  const [view, setView] = useState<View>("active");
  const [search, setSearch] = useState("");
  const [open, setOpen] = useState<Open>(null);
  const [deleting, setDeleting] = useState<LibraryItem | null>(null);
  const [success, setSuccess] = useState("");
  const access = usePublishingAccess(tenantID);
  const channels = access.channels ?? [];
  const { items, error, busy, run } = useLibrary(tenantID, view === "archived", search.trim());
  const photos = usePhotos(tenantID, (items ?? []).flatMap((item) => item.media_ids ?? []));
  const writable = channels.some((c) => c.can_create);
  const show = (next: Open) => {
    setSuccess("");
    setOpen(next);
  };
  const finish = async (change: () => Promise<unknown>, message = "") => {
    if (await run(change)) {
      setOpen(null);
      setSuccess(message);
    }
  };

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold">{t("posts.library.title")}</h1>
        {writable && (
          <button type="button" className={buttonClass} disabled={busy} onClick={() => show({ mode: "edit" })}>
            {t("posts.library.new")}
          </button>
        )}
      </div>
      <Notice error={access.error || error} success={success} />
      {open?.mode === "edit" && (
        <LibraryEditor
          key={open.item?.id ?? "new"}
          tenantID={tenantID}
          channels={channels}
          item={open.item}
          busy={busy}
          onCancel={() => setOpen(null)}
          onSave={(input) => void finish(() => publishingLibrary.save(tenantID, input, open.item))}
        />
      )}
      {open?.mode === "use" && (
        <PostComposer
          key={open.item.id}
          tenantID={tenantID}
          channels={channels}
          template={open.item}
          busy={busy}
          onCancel={() => setOpen(null)}
          onCreate={(input) => void finish(() => publishingPosts.create(tenantID, input), t("posts.library.created"))}
          onEdit={() => {}}
        />
      )}
      <div className="flex flex-wrap items-center gap-3">
        <SegmentedFilter
          label={t("posts.filter")}
          options={[
            { value: "active", label: t("posts.library.active") },
            { value: "archived", label: t("posts.library.archived") },
          ]}
          value={view}
          onChange={setView}
        />
        <Input className="w-64" type="search" aria-label={t("common.search")} placeholder={t("common.search")} value={search} maxLength={100} onChange={(event) => setSearch(event.target.value)} />
      </div>
      {!items ? (
        !error && <p role="status">{t("common.loading")}</p>
      ) : !items.length ? (
        <EmptyState title={t("posts.library.empty")} />
      ) : (
        <div className="space-y-3">
          {items.map((item) => (
            <LibraryCard
              key={item.id}
              item={item}
              channels={channels}
              photos={photos}
              busy={busy}
              onUse={() => show({ mode: "use", item })}
              onEdit={() => show({ mode: "edit", item })}
              onRestore={() => void run(() => publishingLibrary.restore(tenantID, item))}
              onDelete={() => setDeleting(item)}
            />
          ))}
        </div>
      )}
      <ConfirmDialog
        open={!!deleting}
        title={t("posts.library.remove")}
        confirmLabel={t("posts.library.remove")}
        cancelLabel={t("common.close")}
        busy={busy}
        onCancel={() => setDeleting(null)}
        onConfirm={async () => {
          if (deleting) await run(() => publishingLibrary.remove(tenantID, deleting));
          setDeleting(null);
        }}
      >
        <p>{t("posts.library.confirmRemove")}</p>
      </ConfirmDialog>
    </div>
  );
}

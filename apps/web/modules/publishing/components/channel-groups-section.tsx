"use client";

import { useState } from "react";
import { ConfirmDialog, Notice, StatusChip, buttonClass, secondaryClass } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { useChannelGroups } from "../hooks/use-channel-groups";
import type { ChannelGroup } from "../types";
import { GroupForm } from "./group-form";

/** Channel groups on Settings › Channels; shown only to people who can manage them. */
export function ChannelGroupsSection() {
  const { tenant } = useWorkspace();
  const t = useT();
  const { data, members, error, busy, save, remove } = useChannelGroups(tenant?.id ?? "");
  // The group being edited, "new" for a new one, "" for none.
  const [editing, setEditing] = useState("");
  const [deleting, setDeleting] = useState<ChannelGroup | null>(null);
  if (!data?.can_manage) return null;
  const channelName = (id: string) => data.channels.find((c) => c.id === id)?.name;
  const form = (group?: ChannelGroup) => (
    <GroupForm
      group={group}
      channels={data.channels}
      members={members}
      busy={busy}
      onCancel={() => setEditing("")}
      onSave={async (input) => {
        if (await save(input, group)) setEditing("");
      }}
    />
  );
  return (
    <section
      className="mt-6 space-y-3 rounded-xl border border-border bg-surface p-5"
      aria-labelledby="channel-groups"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="channel-groups" className="font-semibold">
          {t("publishingGroups.title")}
        </h2>
        <button className={buttonClass} disabled={busy} onClick={() => setEditing("new")}>
          {t("publishingGroups.add")}
        </button>
      </div>
      <p className="text-sm text-muted">{t("publishingGroups.intro")}</p>
      <Notice error={error} />
      {editing === "new" && form()}
      {!data.groups.length && editing !== "new" && <p className="text-sm text-muted">{t("publishingGroups.empty")}</p>}
      <ul className="divide-y divide-border">
        {data.groups.map((group) => (
          <li key={group.id} className="py-3">
            {editing === group.id ? (
              form(group)
            ) : (
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div className="min-w-0">
                  <p className="font-medium">{group.name}</p>
                  <p className="text-xs text-muted">
                    {group.channel_ids.map(channelName).filter(Boolean).join(", ") || t("publishingGroups.noChannels")}
                    {" · "}
                    {t("publishingGroups.memberCount", { count: group.members.length })}
                  </p>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                  {group.require_approval && <StatusChip tone="warning">{t("publishingGroups.approvalOn")}</StatusChip>}
                  <button className={secondaryClass} disabled={busy} onClick={() => setEditing(group.id)}>
                    {t("publishingGroups.edit")}
                  </button>
                  <button className={secondaryClass} disabled={busy} onClick={() => setDeleting(group)}>
                    {t("publishingGroups.delete")}
                  </button>
                </div>
              </div>
            )}
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={!!deleting}
        title={t("publishingGroups.delete")}
        confirmLabel={t("publishingGroups.delete")}
        cancelLabel={t("publishingGroups.cancel")}
        busy={busy}
        onCancel={() => setDeleting(null)}
        onConfirm={async () => {
          if (deleting) await remove(deleting);
          setDeleting(null);
        }}
      >
        <p>{t("publishingGroups.confirmDelete", { name: deleting?.name ?? "" })}</p>
      </ConfirmDialog>
    </section>
  );
}

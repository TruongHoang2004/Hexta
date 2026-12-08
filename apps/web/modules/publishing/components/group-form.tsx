"use client";

import { useState } from "react";
import type { TenantMember } from "@hexta/sdk";
import { Checkbox, Input } from "@hexta/ui";
import { Field, Picker, buttonClass, secondaryClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { ChannelGroup, GroupInput, PublishingChannel, PublishingRole } from "../types";

const roles: PublishingRole[] = ["manager", "approver", "editor", "viewer"];

interface Props {
  group?: ChannelGroup;
  channels: PublishingChannel[];
  members: TenantMember[];
  busy: boolean;
  onSave: (input: GroupInput) => void;
  onCancel: () => void;
}

/** One group edited as a whole: name, approval, its channels and each member's role. */
export function GroupForm({ group, channels, members, busy, onSave, onCancel }: Props) {
  const t = useT();
  const [name, setName] = useState(group?.name ?? "");
  const [approval, setApproval] = useState(group?.require_approval ?? false);
  const [chosen, setChosen] = useState<string[]>(group?.channel_ids ?? []);
  const [assigned, setAssigned] = useState<Record<string, PublishingRole | "">>(() =>
    Object.fromEntries((group?.members ?? []).map((m) => [m.user_id, m.role])),
  );
  const options = [
    { value: "", label: t("publishingGroups.noRole") },
    ...roles.map((role) => ({ value: role, label: t(`publishingGroups.roles.${role}`) })),
  ];
  return (
    <form
      className="space-y-4 rounded-lg border border-border p-4"
      onSubmit={(event) => {
        event.preventDefault();
        onSave({
          name,
          require_approval: approval,
          // A disconnected channel is no longer listed but stays in the group.
          channel_ids: chosen,
          members: Object.entries(assigned).flatMap(([user_id, role]) => (role ? [{ user_id, role }] : [])),
        });
      }}
    >
      <Field title={t("publishingGroups.name")}>
        <Input value={name} onChange={(event) => setName(event.target.value)} maxLength={80} required />
      </Field>
      <label className="flex items-center gap-2 text-sm">
        <Checkbox checked={approval} onCheckedChange={(next) => setApproval(next === true)} />
        {t("publishingGroups.requireApproval")}
      </label>
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">{t("publishingGroups.channels")}</legend>
        {!channels.length && <p className="text-sm text-muted">{t("publishingGroups.noChannels")}</p>}
        {channels.map((channel) => (
          <label key={channel.id} className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={chosen.includes(channel.id)}
              onCheckedChange={(next) =>
                setChosen((current) =>
                  next === true ? [...current, channel.id] : current.filter((id) => id !== channel.id),
                )
              }
            />
            {channel.name || channel.id}
          </label>
        ))}
      </fieldset>
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">{t("publishingGroups.members")}</legend>
        <p className="text-xs text-muted">{t("publishingGroups.adminsHint")}</p>
        {members.map((member) => (
          <div key={member.user_id} className="flex flex-wrap items-center justify-between gap-2 text-sm">
            <span className="min-w-0 break-all">{member.email || member.user_id}</span>
            <Picker
              className="w-48"
              aria-label={member.email || member.user_id}
              options={options}
              value={assigned[member.user_id] ?? ""}
              onChange={(role) => setAssigned((current) => ({ ...current, [member.user_id]: role as PublishingRole }))}
            />
          </div>
        ))}
      </fieldset>
      <div className="flex flex-wrap gap-2">
        <button className={buttonClass} disabled={busy}>
          {t("publishingGroups.save")}
        </button>
        <button type="button" className={secondaryClass} disabled={busy} onClick={onCancel}>
          {t("publishingGroups.cancel")}
        </button>
      </div>
    </form>
  );
}

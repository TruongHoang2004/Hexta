"use client";

import { useState } from "react";
import type { TenantMember } from "@hexta/sdk";
import { Picker, secondaryClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { useMemberName } from "@/lib/members";

/**
 * Owner-only control to give the conversation to a member of its agent's team: the session that is open closes and
 * the member's opens. `team` lists who may be picked (null while unknown: every current member, the API checks);
 * the member already handling the conversation is left out.
 */
export function AssignControl({
  members,
  team,
  teamName,
  currentHandler,
  disabled,
  onAssign,
}: {
  members: TenantMember[];
  team: readonly string[] | null;
  teamName: string;
  currentHandler: string | null;
  disabled: boolean;
  onAssign: (memberID: string) => void;
}) {
  const t = useT();
  const memberName = useMemberName(members);
  const [memberID, setMemberID] = useState("");
  const options = members
    .filter((member) => (team === null || team.includes(member.user_id)) && member.user_id !== currentHandler)
    .map((member) => ({ value: member.user_id, label: memberName(member.user_id) }));
  return (
    <div className="space-y-2 border-t border-border pt-3">
      <label className="block space-y-1.5 text-sm">
        {t("desk.actions.assignTo")}
        <Picker
          disabled={disabled || !options.length}
          value={memberID}
          onChange={setMemberID}
          placeholder={t("desk.actions.assignPlaceholder")}
          options={options}
        />
      </label>
      <p className="text-xs text-muted">
        {teamName ? t("desk.actions.assignHintTeam", { team: teamName }) : t("desk.actions.assignHint")}
      </p>
      <button
        type="button"
        className={secondaryClass}
        disabled={disabled || !memberID || !options.some((option) => option.value === memberID)}
        onClick={() => onAssign(memberID)}
      >
        {t("desk.actions.assign")}
      </button>
    </div>
  );
}

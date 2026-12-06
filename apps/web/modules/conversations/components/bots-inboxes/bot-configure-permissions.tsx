"use client";

import { Checkbox } from "@hexta/ui";
import { Notice } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { useBotConfigureGrants } from "../../hooks/use-bot-configure-grants";
import { useTenantMembers } from "../../hooks/use-tenant-members";

/** Owner only: which members may edit bot playbooks, use the playground and manage test cases (owner decision B4). */
export function BotConfigurePermissions() {
  const t = useT();
  const { tenant } = useWorkspace();
  const tenantID = tenant?.id ?? "";
  const { members } = useTenantMembers(tenantID);
  const state = useBotConfigureGrants(tenantID, true);
  const others = members.filter((member) => member.role !== "owner");
  return (
    <section aria-labelledby="bot-permissions-heading" className="space-y-3">
      <h3 id="bot-permissions-heading" className="font-semibold">
        {t("botsInboxes.permissions.title")}
      </h3>
      <p className="text-sm text-muted">{t("botsInboxes.permissions.hint")}</p>
      <Notice error={state.error} success="" />
      {others.length === 0 ? (
        <p className="text-sm text-muted">{t("botsInboxes.permissions.none")}</p>
      ) : (
        <ul className="divide-y divide-border rounded-xl border border-border bg-surface">
          {others.map((member) => (
            <li key={member.user_id} className="p-3">
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={state.isGranted(member.user_id)}
                  disabled={state.busy || state.loading}
                  onCheckedChange={(checked) => void state.set(member.user_id, checked === true)}
                />
                {member.email ?? member.user_id}
              </label>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

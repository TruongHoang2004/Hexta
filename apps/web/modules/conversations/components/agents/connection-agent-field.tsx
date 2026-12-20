"use client";

import { Field, Picker } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { Agent } from "../../services/agents";

/**
 * The agent a channel connection answers with; the owner changes it, everyone else reads it. A change applies to new
 * conversations: one a person is involved in (waiting for staff or handled by a member) finishes on the old agent.
 */
export function ConnectionAgentField({
  agents,
  value,
  canManage,
  busy,
  onChange,
}: {
  agents: Agent[];
  value: Agent | undefined;
  canManage: boolean;
  busy: boolean;
  onChange: (agentID: string) => void;
}) {
  const t = useT();
  if (!canManage) {
    return value ? (
      <p className="text-sm text-muted">
        {t("agents.connection.label")}: {value.name}
      </p>
    ) : null;
  }
  return (
    <Field title={t("agents.connection.label")}>
      <Picker
        options={agents.map((agent) => ({ value: agent.id, label: `${agent.name} · ${t(`agents.kind.${agent.kind}`)}` }))}
        value={value?.id ?? ""}
        disabled={busy}
        onChange={(agentID) => {
          if (agentID && agentID !== value?.id) onChange(agentID);
        }}
      />
      <span className="block text-xs font-normal text-muted">{t("agents.connection.hint")}</span>
    </Field>
  );
}

"use client";

import { Button } from "@hexta/ui";
import { StatusChip } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { ChannelConnection } from "@/modules/settings";
import { minutesToHours } from "../../services/agent-forms";
import type { Agent, Team } from "../../services/agents";

/** The tenant's routing agents with their kind, state, team, window and channels. */
export function AgentList({
  agents,
  teams,
  connections,
  canManage,
  busy,
  onEdit,
  onPlaybook,
}: {
  agents: Agent[];
  teams: Team[];
  connections: Record<string, ChannelConnection>;
  canManage: boolean;
  busy: boolean;
  onEdit: (agent: Agent) => void;
  /** Opens a bot agent's reply style; absent while another form is open. */
  onPlaybook?: (agent: Agent) => void;
}) {
  const t = useT();
  const teamName = (id: string) => teams.find((team) => team.id === id)?.name ?? "";
  const channelName = (id: string) => connections[id]?.account_name || id;
  return (
    <ul className="divide-y divide-border rounded-xl border border-border bg-surface">
      {agents.map((agent) => {
        const bot = agent.type === "bot";
        const on = agent.status === "active";
        return (
          <li key={agent.id} className="flex flex-wrap items-start justify-between gap-3 p-4">
            <div className="min-w-0 space-y-1">
              <p className="flex flex-wrap items-center gap-2 font-medium">
                {agent.name}
                <StatusChip>{t(`agents.kind.${bot ? "ai" : "team"}`)}</StatusChip>
                {agent.is_default && <StatusChip tone="success">{t("agents.agent.defaultChip")}</StatusChip>}
                {bot && <StatusChip tone={on ? "success" : "neutral"}>{on ? t("agents.agent.on") : t("agents.agent.off")}</StatusChip>}
                {bot && on && (
                  <StatusChip tone={agent.review_policy !== "none" ? "warning" : "neutral"}>
                    {agent.review_policy !== "none" ? t("agents.agent.reviewed") : t("agents.agent.autoSend")}
                  </StatusChip>
                )}
              </p>
              <p className="text-sm text-muted">
                {t("agents.agent.teamOf", { team: teamName(agent.team_id) })} ·{" "}
                {t("agents.agent.window", { hours: minutesToHours(agent.session_inactivity_minutes) })} ·{" "}
                {agent.connection_ids.length
                  ? t("agents.agent.channels", { channels: agent.connection_ids.map(channelName).join(", ") })
                  : t("agents.agent.noChannels")}
              </p>
            </div>
            <div className="flex flex-wrap gap-2">
              {bot && onPlaybook && (
                <Button type="button" variant="outline" disabled={busy} onClick={() => onPlaybook(agent)}>
                  {t("agents.playbook.open")}
                </Button>
              )}
              {canManage && (
                <Button type="button" variant="outline" disabled={busy} onClick={() => onEdit(agent)}>
                  {t("agents.edit")}
                </Button>
              )}
            </div>
          </li>
        );
      })}
    </ul>
  );
}

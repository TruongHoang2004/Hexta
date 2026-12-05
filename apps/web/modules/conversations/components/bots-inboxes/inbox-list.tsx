"use client";

import { Button } from "@hexta/ui";
import { StatusChip, inputClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { platformLabel, type ChannelConnection } from "@/modules/settings";
import { inboxBot, minutesToHours } from "../../services/bot-inbox-forms";
import type { Inbox, Responder, Team } from "../../services/bots-inboxes";

/** The tenant's inboxes: who answers each one, its team and window, and its channels (the owner can move them). */
export function InboxList({
  inboxes,
  responders,
  teams,
  connections,
  canManage,
  busy,
  onEdit,
  onMove,
}: {
  inboxes: Inbox[];
  responders: Responder[];
  teams: Team[];
  connections: Record<string, ChannelConnection>;
  canManage: boolean;
  busy: boolean;
  onEdit: (inbox: Inbox) => void;
  onMove: (inbox: string, connection: string) => void;
}) {
  const t = useT();
  const teamName = (id: string) => teams.find((team) => team.id === id)?.name ?? id;
  return (
    <ul className="divide-y divide-border rounded-xl border border-border bg-surface">
      {inboxes.map((inbox) => {
        const bot = inboxBot(responders, inbox.first_agent_id);
        return (
          <li key={inbox.id} className="space-y-3 p-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="min-w-0 space-y-1">
                <p className="flex flex-wrap items-center gap-2 font-medium">
                  {inbox.name}
                  {inbox.is_default && <StatusChip>{t("botsInboxes.inbox.default")}</StatusChip>}
                </p>
                <p className="text-sm text-muted">
                  {bot
                    ? bot.enabled
                      ? t("botsInboxes.inbox.answeredBy", { name: bot.name })
                      : t("botsInboxes.inbox.botDisabled", { name: bot.name, team: teamName(inbox.fallback_team_id) })
                    : t("botsInboxes.inbox.straightToTeam", { team: teamName(inbox.fallback_team_id) })}
                  {" · "}
                  {t("botsInboxes.inbox.window", { hours: minutesToHours(inbox.turn_inactivity_minutes) })}
                </p>
              </div>
              {canManage && (
                <Button type="button" variant="outline" disabled={busy} onClick={() => onEdit(inbox)}>
                  {t("botsInboxes.edit")}
                </Button>
              )}
            </div>
            {inbox.connection_ids.length === 0 ? (
              <p className="text-sm text-muted">{t("botsInboxes.inbox.noChannels")}</p>
            ) : (
              <ul className="space-y-2" aria-label={t("botsInboxes.inbox.channels", { name: inbox.name })}>
                {inbox.connection_ids.map((id) => {
                  const connection = connections[id];
                  const label = connection ? `${platformLabel[connection.platform]} · ${connection.account_name}` : id;
                  return (
                    <li key={id} className="flex flex-wrap items-center justify-between gap-2 text-sm">
                      <span className="min-w-0 truncate">{label}</span>
                      {canManage && inboxes.length > 1 && (
                        <select
                          className={`${inputClass} w-auto`}
                          aria-label={t("botsInboxes.inbox.moveLabel", { channel: label })}
                          value=""
                          disabled={busy}
                          onChange={(e) => e.target.value && onMove(e.target.value, id)}
                        >
                          <option value="">{t("botsInboxes.inbox.moveTo")}</option>
                          {inboxes
                            .filter((other) => other.id !== inbox.id)
                            .map((other) => (
                              <option key={other.id} value={other.id}>
                                {other.name}
                              </option>
                            ))}
                        </select>
                      )}
                    </li>
                  );
                })}
              </ul>
            )}
          </li>
        );
      })}
    </ul>
  );
}

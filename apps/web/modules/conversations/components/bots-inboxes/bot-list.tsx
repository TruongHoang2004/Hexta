"use client";

import { Button } from "@hexta/ui";
import { StatusChip } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { Bot, Inbox, Team } from "../../services/bots-inboxes";

/** The tenant's bots with their state and the inboxes they answer. */
export function BotList({
  bots,
  inboxes,
  teams,
  canManage,
  busy,
  onEdit,
  onPlaybook,
}: {
  bots: Bot[];
  inboxes: Inbox[];
  teams: Team[];
  canManage: boolean;
  busy: boolean;
  onEdit: (bot: Bot) => void;
  /** Opens an AI bot's reply style; absent while another form is open. */
  onPlaybook?: (bot: Bot) => void;
}) {
  const t = useT();
  const inboxName = (id: string) => inboxes.find((inbox) => inbox.id === id)?.name ?? id;
  return (
    <ul className="divide-y divide-border rounded-xl border border-border bg-surface">
      {bots.map((bot) => (
        <li key={bot.id} className="flex flex-wrap items-start justify-between gap-3 p-4">
          <div className="min-w-0 space-y-1">
            <p className="flex flex-wrap items-center gap-2 font-medium">
              {bot.name}
              <StatusChip tone={bot.enabled ? "success" : "neutral"}>
                {bot.enabled ? t("botsInboxes.bot.on") : t("botsInboxes.bot.off")}
              </StatusChip>
              {bot.enabled && bot.brain !== "team" && (
                <StatusChip tone={bot.review_required ? "warning" : "neutral"}>
                  {bot.review_required ? t("botsInboxes.bot.reviewed") : t("botsInboxes.bot.autoSend")}
                </StatusChip>
              )}
              {bot.enabled && !bot.review_required && (bot.auto_send_answers || bot.auto_send_written_answers) && (
                <StatusChip tone="success">{t("botsInboxes.bot.aiAutoSend")}</StatusChip>
              )}
            </p>
            <p className="text-sm text-muted">
              {t(`botsInboxes.brain.${bot.brain}`)}
              {bot.team_id ? ` (${teams.find((team) => team.id === bot.team_id)?.name ?? ""})` : ""} ·{" "}
              {bot.inbox_ids.length
                ? t("botsInboxes.bot.answers", { inboxes: bot.inbox_ids.map(inboxName).join(", ") })
                : t("botsInboxes.bot.unused")}
            </p>
          </div>
          <div className="flex flex-wrap gap-2">
            {bot.brain === "ai" && onPlaybook && (
              <Button type="button" variant="outline" disabled={busy} onClick={() => onPlaybook(bot)}>
                {t("botsInboxes.playbook.open")}
              </Button>
            )}
            {canManage && (
              <Button type="button" variant="outline" disabled={busy} onClick={() => onEdit(bot)}>
                {t("botsInboxes.edit")}
              </Button>
            )}
          </div>
        </li>
      ))}
    </ul>
  );
}

"use client";

import { Button } from "@hexta/ui";
import { StatusChip } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { Responder, Team } from "../../services/bots-inboxes";

/** The tenant's staff teams with their members; the default team (every member) is read-only. */
export function TeamList({
  teams,
  people,
  canManage,
  busy,
  onEdit,
}: {
  teams: Team[];
  people: Responder[];
  canManage: boolean;
  busy: boolean;
  onEdit: (team: Team) => void;
}) {
  const t = useT();
  const name = (member: string) =>
    people.find((person) => person.member_id === member)?.name;
  return (
    <ul className="divide-y divide-border rounded-xl border border-border bg-surface">
      {teams.map((team) => {
        const names = team.member_ids
          .map(name)
          .filter((value): value is string => !!value);
        return (
          <li
            key={team.id}
            className="flex flex-wrap items-start justify-between gap-3 p-4"
          >
            <div className="min-w-0 space-y-1">
              <p className="flex flex-wrap items-center gap-2 font-medium">
                {team.name}
                {team.is_default && (
                  <StatusChip>{t("botsInboxes.team.default")}</StatusChip>
                )}
              </p>
              <p className="text-sm text-muted">
                {team.is_default
                  ? t("botsInboxes.team.defaultHint")
                  : names.join(", ") ||
                    t("botsInboxes.team.memberCount", {
                      count: team.member_ids.length,
                    })}
              </p>
            </div>
            {canManage && !team.is_default && (
              <Button
                type="button"
                variant="outline"
                disabled={busy}
                onClick={() => onEdit(team)}
              >
                {t("botsInboxes.edit")}
              </Button>
            )}
          </li>
        );
      })}
    </ul>
  );
}

"use client";

import { useState } from "react";
import { Button } from "@hexta/ui";
import { Notice } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { useAgents } from "../../hooks/use-agents";
import { useAgentsEditor } from "../../hooks/use-agents-editor";
import { TeamForm } from "./team-form";
import { TeamList } from "./team-list";

/** Settings › Teams (EPIC-013 R3): groups of members that team agents route to and bot agents hand over to. */
export function TeamsScreen() {
  const { tenant, isOwner } = useWorkspace();
  const t = useT();
  const tenantID = tenant?.id ?? "";
  const [revision, setRevision] = useState(0);
  const { data, loading, error } = useAgents(tenantID, revision);
  const editor = useAgentsEditor(tenantID, () => setRevision((value) => value + 1));
  const editing = editor.editing;

  return (
    <div className="max-w-3xl space-y-6">
      <div>
        <h2 className="text-lg font-semibold">{t("agents.teamsPage.title")}</h2>
        <p className="mt-1 text-sm text-muted">{t("agents.teamsPage.intro")}</p>
        {!isOwner && <p className="mt-1 text-sm text-muted">{t("agents.ownerOnly")}</p>}
      </div>
      <Notice error={editor.error || error} success={editor.notice ? t(`agents.notice.${editor.notice}`) : ""} />
      {loading && !data.teams.length ? (
        <p role="status" className="text-sm text-muted">
          {t("common.loading")}
        </p>
      ) : (
        <section aria-label={t("agents.teamsPage.title")} className="space-y-3">
          {isOwner && !editing && (
            <div className="flex justify-end">
              <Button type="button" variant="outline" disabled={editor.busy} onClick={() => editor.openTeam()}>
                {t("agents.team.add")}
              </Button>
            </div>
          )}
          {editing?.kind === "team" && (
            <TeamForm
              form={editing.form}
              people={data.people}
              valid={editor.valid}
              busy={editor.busy}
              onChange={editor.changeTeam}
              onSave={editor.save}
              onCancel={editor.close}
            />
          )}
          <TeamList teams={data.teams} people={data.people} canManage={isOwner && !editing} busy={editor.busy} onEdit={editor.openTeam} />
        </section>
      )}
    </div>
  );
}

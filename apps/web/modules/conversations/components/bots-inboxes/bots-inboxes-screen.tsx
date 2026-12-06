"use client";

import { useState } from "react";
import { Button } from "@hexta/ui";
import { Notice } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { useBotsInboxes } from "../../hooks/use-bots-inboxes";
import { useBotsInboxesEditor } from "../../hooks/use-bots-inboxes-editor";
import { BotConfigurePermissions } from "./bot-configure-permissions";
import { BotForm } from "./bot-form";
import { BotList } from "./bot-list";
import { InboxForm } from "./inbox-form";
import { InboxList } from "./inbox-list";
import { PlaybookEditor } from "./playbook-editor";
import { TeamForm } from "./team-form";
import { TeamList } from "./team-list";

/**
 * Settings › Bots & inboxes (agent conversation P7b): the tenant's bots and, per inbox, which bot answers its channels
 * (or none: straight to the team), the fallback team and how long an inactive conversation stays open. Every member
 * reads; only the owner changes it. The reply mode screen still controls the default inbox.
 */
export function BotsInboxesScreen() {
  const { tenant, isOwner } = useWorkspace();
  const t = useT();
  const tenantID = tenant?.id ?? "";
  const [revision, setRevision] = useState(0);
  // The AI bot whose reply style (playbook) is open; it edits on its own, apart from the bot/inbox/team forms.
  const [playbookBotID, setPlaybookBotID] = useState("");
  const { data, loading, error } = useBotsInboxes(tenantID, revision);
  const playbookBot = data.bots.find((bot) => bot.id === playbookBotID && bot.brain === "ai");
  const editor = useBotsInboxesEditor(tenantID, () => setRevision((value) => value + 1));
  const defaultTeam = data.teams.find((team) => team.is_default)?.id ?? data.teams[0]?.id ?? "";
  const editing = editor.editing;
  const people = data.responders.filter((item) => item.kind === "person");

  return (
    <div className="max-w-3xl space-y-6">
      <div>
        <h2 className="text-lg font-semibold">{t("botsInboxes.title")}</h2>
        <p className="mt-1 text-sm text-muted">{t("botsInboxes.intro")}</p>
        {!isOwner && <p className="mt-1 text-sm text-muted">{t("botsInboxes.ownerOnly")}</p>}
      </div>
      <Notice error={editor.error || error} success={editor.notice ? t(`botsInboxes.notice.${editor.notice}`) : ""} />
      {loading && !data.inboxes.length ? (
        <p role="status" className="text-sm text-muted">
          {t("common.loading")}
        </p>
      ) : (
        <>
          <section aria-labelledby="inboxes-heading" className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 id="inboxes-heading" className="font-semibold">
                {t("botsInboxes.inboxesTitle")}
              </h3>
              {isOwner && !editing && (
                <Button type="button" variant="outline" disabled={editor.busy || !defaultTeam} onClick={() => editor.openInbox(defaultTeam)}>
                  {t("botsInboxes.inbox.add")}
                </Button>
              )}
            </div>
            {editing?.kind === "inbox" && (
              <InboxForm
                form={editing.form}
                responders={data.responders}
                teams={data.teams}
                valid={editor.valid}
                busy={editor.busy}
                onChange={editor.changeInbox}
                onSave={editor.save}
                onCancel={editor.close}
              />
            )}
            <InboxList
              inboxes={data.inboxes}
              responders={data.responders}
              teams={data.teams}
              connections={data.connections}
              canManage={isOwner && !editing}
              busy={editor.busy}
              onEdit={(inbox) => editor.openInbox(defaultTeam, inbox)}
              onMove={editor.move}
            />
          </section>
          <section aria-labelledby="bots-heading" className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 id="bots-heading" className="font-semibold">
                {t("botsInboxes.botsTitle")}
              </h3>
              {isOwner && !editing && (
                <Button type="button" variant="outline" disabled={editor.busy} onClick={() => editor.openBot()}>
                  {t("botsInboxes.bot.add")}
                </Button>
              )}
            </div>
            {editing?.kind === "bot" && (
              <BotForm
                form={editing.form}
                readiness={data.bots.find((bot) => bot.id === editing.form.id)?.ai_answers}
                teams={data.teams}
                valid={editor.valid}
                busy={editor.busy}
                onChange={editor.changeBot}
                onSave={editor.save}
                onCancel={editor.close}
              />
            )}
            {playbookBot && <PlaybookEditor key={playbookBot.id} bot={playbookBot} onClose={() => setPlaybookBotID("")} />}
            <BotList
              bots={data.bots}
              inboxes={data.inboxes}
              teams={data.teams}
              canManage={isOwner && !editing && !playbookBot}
              busy={editor.busy}
              onEdit={editor.openBot}
              onPlaybook={editing || playbookBot ? undefined : (bot) => setPlaybookBotID(bot.id)}
            />
          </section>
          <section aria-labelledby="teams-heading" className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h3 id="teams-heading" className="font-semibold">
                {t("botsInboxes.teamsTitle")}
              </h3>
              {isOwner && !editing && (
                <Button type="button" variant="outline" disabled={editor.busy} onClick={() => editor.openTeam()}>
                  {t("botsInboxes.team.add")}
                </Button>
              )}
            </div>
            {editing?.kind === "team" && (
              <TeamForm
                form={editing.form}
                people={people}
                valid={editor.valid}
                busy={editor.busy}
                onChange={editor.changeTeam}
                onSave={editor.save}
                onCancel={editor.close}
              />
            )}
            <TeamList teams={data.teams} people={people} canManage={isOwner && !editing} busy={editor.busy} onEdit={editor.openTeam} />
          </section>
          {isOwner && <BotConfigurePermissions />}
        </>
      )}
    </div>
  );
}

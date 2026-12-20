"use client";

import { useState } from "react";
import { Button } from "@hexta/ui";
import { Notice } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { useAgents } from "../../hooks/use-agents";
import { useAgentsEditor } from "../../hooks/use-agents-editor";
import { useAIInstructions } from "../../hooks/use-ai-instructions";
import { AgentForm } from "./agent-form";
import { AgentList } from "./agent-list";
import { AIInstructionsCard } from "./ai-instructions-card";
import { BotConfigurePermissions } from "./bot-configure-permissions";
import { PlaybookEditor } from "./playbook-editor";

/**
 * Settings › Agents (EPIC-013 R3, replacing Bots & inboxes and Reply mode): the routing agents each channel answers
 * with (a bot agent or a team agent), the default agent, each bot agent's reply style, the workspace AI instructions
 * and who may configure bots. Every member reads; only the owner changes agents.
 */
export function AgentsScreen() {
  const { tenant, isOwner } = useWorkspace();
  const t = useT();
  const tenantID = tenant?.id ?? "";
  const [revision, setRevision] = useState(0);
  // The bot agent whose reply style (playbook) is open; it edits on its own, apart from the agent form.
  const [playbookAgentID, setPlaybookAgentID] = useState("");
  const { data, loading, error } = useAgents(tenantID, revision);
  const editor = useAgentsEditor(tenantID, () => setRevision((value) => value + 1));
  const instructions = useAIInstructions(tenantID);
  const defaultTeam = data.teams.find((team) => team.is_default)?.id ?? data.teams[0]?.id ?? "";
  const playbookBot = data.bots.find((bot) => bot.agent_id === playbookAgentID);
  const editing = editor.editing;

  return (
    <div className="max-w-3xl space-y-6">
      <div>
        <h2 className="text-lg font-semibold">{t("agents.title")}</h2>
        <p className="mt-1 text-sm text-muted">{t("agents.intro")}</p>
        {!isOwner && <p className="mt-1 text-sm text-muted">{t("agents.ownerOnly")}</p>}
      </div>
      <Notice error={editor.error || error} success={editor.notice ? t(`agents.notice.${editor.notice}`) : ""} />
      {loading && !data.agents.length ? (
        <p role="status" className="text-sm text-muted">
          {t("common.loading")}
        </p>
      ) : (
        <section aria-labelledby="agents-heading" className="space-y-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h3 id="agents-heading" className="font-semibold">
              {t("agents.agentsTitle")}
            </h3>
            {isOwner && !editing && (
              <Button type="button" variant="outline" disabled={editor.busy || !defaultTeam} onClick={() => editor.openAgent(defaultTeam)}>
                {t("agents.agent.add")}
              </Button>
            )}
          </div>
          {editing?.kind === "agent" && (
            <AgentForm
              form={editing.form}
              teams={data.teams}
              valid={editor.valid}
              busy={editor.busy}
              onChange={editor.changeAgent}
              onSave={editor.save}
              onCancel={editor.close}
            />
          )}
          {playbookBot && <PlaybookEditor key={playbookBot.id} bot={playbookBot} onClose={() => setPlaybookAgentID("")} />}
          <AgentList
            agents={data.agents}
            teams={data.teams}
            connections={data.connections}
            canManage={isOwner && !editing && !playbookBot}
            busy={editor.busy}
            onEdit={(agent) => editor.openAgent(defaultTeam, agent)}
            onPlaybook={editing || playbookBot ? undefined : (agent) => setPlaybookAgentID(agent.id)}
          />
        </section>
      )}
      <AIInstructionsCard state={instructions} isOwner={isOwner} />
      {isOwner && <BotConfigurePermissions />}
    </div>
  );
}

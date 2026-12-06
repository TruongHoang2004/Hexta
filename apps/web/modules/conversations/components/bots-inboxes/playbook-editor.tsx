"use client";

import { Button } from "@hexta/ui";
import { ConflictBanner, Notice, Picker, StatusChip } from "@/components/primitives";
import { useWorkspace } from "@/components/layout/workspace-context";
import { useT } from "@/lib/i18n/provider";
import { useBotConfigureAccess } from "../../hooks/use-bot-configure-access";
import { useActiveScripts } from "../../hooks/use-active-scripts";
import { useBotPlaybook } from "../../hooks/use-bot-playbook";
import { useKnowledgeTags } from "../../hooks/use-knowledge-tags";
import type { Bot } from "../../services/bots-inboxes";
import { playbookLimits } from "../../services/bot-playbooks";
import { PlaybookExamplesField } from "./playbook-examples-field";
import { PlaybookHoursField } from "./playbook-hours-field";
import { PlaybookKnowledgeField } from "./playbook-knowledge-field";
import { PlaybookPlayground } from "./playbook-playground";
import { PlaybookTestsPanel } from "./playbook-tests-panel";
import { PlaybookRulesFields } from "./playbook-rules-fields";
import { PlaybookRulesList } from "./playbook-rules-list";
import { PlaybookToolsField } from "./playbook-tools-field";
import { PlaybookStyleFields } from "./playbook-style-fields";

/**
 * An AI bot's reply style (tenant bot customization P1): persona, do/don't, guidance and examples, edited as a draft
 * and published when ready. Members read; only the owner edits. It never changes prices, policies or facts.
 */
export function PlaybookEditor({ bot, onClose }: { bot: Bot; onClose: () => void }) {
  const t = useT();
  const { tenant } = useWorkspace();
  // The owner and members the owner allowed to configure bots edit; everyone else reads (owner decision B4).
  const isOwner = useBotConfigureAccess(tenant?.id ?? "").can_configure;
  const state = useBotPlaybook(tenant?.id ?? "", bot.id);
  const knowledgeTags = useKnowledgeTags(tenant?.id ?? "");
  const formID = `playbook-form-${bot.id}`;
  const scripts = useActiveScripts(tenant?.id ?? "");
  const { playbook, form, problem } = state;
  const readOnly = !isOwner || state.busy;

  return (
    <section aria-labelledby="playbook-title" className="space-y-4 rounded-xl border border-border bg-surface p-5">
      <div className="space-y-1">
        <h3 id="playbook-title" className="flex flex-wrap items-center gap-2 font-semibold">
          {t("botsInboxes.playbook.title", { name: bot.name })}
          {playbook && (
            <StatusChip tone={playbook.active ? "success" : "neutral"}>
              {playbook.active
                ? t("botsInboxes.playbook.publishedVersion", { number: playbook.active.number })
                : t("botsInboxes.playbook.notPublished")}
            </StatusChip>
          )}
          {playbook?.draft && <StatusChip tone="warning">{t("botsInboxes.playbook.hasDraft")}</StatusChip>}
        </h3>
        <p className="text-sm text-muted">{t("botsInboxes.playbook.intro")}</p>
        <p className="text-xs text-muted">{t("botsInboxes.playbook.floor")}</p>
      </div>
      {state.conflict ? (
        <ConflictBanner message={t("botsInboxes.playbook.conflict")} actionLabel={t("replyMode.reload")} onReload={state.reload} />
      ) : (
        <Notice error={state.error} success={state.notice ? t(`botsInboxes.playbook.notice.${state.notice}`) : ""} />
      )}
      {state.loading && !playbook ? (
        <p role="status" className="text-sm text-muted">
          {t("common.loading")}
        </p>
      ) : (
        playbook && (
          // The playground and test panels hold their own forms, so they sit outside this form (nested forms make the
          // browser submit the page); the save button reaches it through its id.
          <div className="space-y-5">
            <form
              id={formID}
              className="space-y-5"
              onSubmit={(event) => {
                event.preventDefault();
                if (isOwner && state.dirty) void state.saveDraft();
              }}
            >
              {isOwner && state.presets.length > 0 && (
                <div className="space-y-1.5 text-sm">
                  <span className="font-medium">{t("botsInboxes.playbook.preset")}</span>
                  <Picker
                    options={state.presets.map((preset) => ({ value: preset.id, label: `${preset.name} — ${preset.description}` }))}
                    value=""
                    placeholder={t("botsInboxes.playbook.presetPlaceholder")}
                    disabled={state.busy}
                    onChange={(value) => {
                      const preset = state.presets.find((item) => item.id === value);
                      if (preset) state.applyPreset(preset);
                    }}
                  />
                </div>
              )}
              <PlaybookStyleFields persona={form.persona} readOnly={readOnly} onChange={state.edit} />
              <PlaybookRulesFields persona={form.persona} readOnly={readOnly} onChange={state.edit} />
              <PlaybookExamplesField examples={form.persona.examples} readOnly={readOnly} onChange={(examples) => state.edit({ examples })} />
              <PlaybookHoursField hours={form.hours} readOnly={readOnly} onChange={state.setHours} />
              <PlaybookRulesList rules={form.rules} scripts={scripts} readOnly={readOnly} onChange={state.setRules} />
              <PlaybookToolsField disabled={form.disabled_tools} readOnly={readOnly} onChange={state.setDisabledTools} />
              <PlaybookKnowledgeField
                available={knowledgeTags}
                selected={form.knowledge_tags}
                readOnly={readOnly}
                onChange={state.setKnowledgeTags}
              />
              {playbook.draft_preview && (
                <details className="rounded-lg border border-border p-3 text-sm">
                  <summary className="cursor-pointer font-medium">{t("botsInboxes.playbook.preview")}</summary>
                  <pre className="mt-2 whitespace-pre-wrap break-words font-sans text-xs text-muted">{playbook.draft_preview}</pre>
                </details>
              )}
            </form>
            {playbook.draft || playbook.active ? (
              <div className="space-y-4">
                {isOwner && <PlaybookPlayground tenantID={tenant?.id ?? ""} botID={bot.id} hasActive={playbook.active !== null} />}
                <PlaybookTestsPanel
                  tenantID={tenant?.id ?? ""}
                  botID={bot.id}
                  playbook={playbook}
                  rules={form.rules}
                  isOwner={isOwner}
                  onTested={state.refresh}
                />
              </div>
            ) : (
              <p className="text-xs text-muted">{t("botsInboxes.playbook.saveFirst")}</p>
            )}
            {isOwner && problem && (
              <p role="alert" className="text-sm text-error">
                {t(`botsInboxes.playbook.problems.${problem}`, { max: playbookLimits.listItems, examples: playbookLimits.examples })}
              </p>
            )}
            <div className="flex flex-wrap gap-2">
              {isOwner && (
                <>
                  <Button type="submit" form={formID} disabled={state.busy || !state.dirty || problem !== null}>
                    {state.busy ? t("botsInboxes.saving") : t("botsInboxes.playbook.saveDraft")}
                  </Button>
                  <Button type="button" disabled={state.busy || !state.publishable || problem !== null} onClick={() => void state.publish()}>
                    {t("botsInboxes.playbook.publish")}
                  </Button>
                  <Button type="button" variant="outline" disabled={state.busy || !state.dirty} onClick={state.discard}>
                    {t("botsInboxes.playbook.discard")}
                  </Button>
                  {playbook.active && playbook.draft && (
                    <Button type="button" variant="outline" disabled={state.busy} onClick={() => void state.restoreActive()}>
                      {t("botsInboxes.playbook.restore")}
                    </Button>
                  )}
                </>
              )}
              <Button type="button" variant="outline" disabled={state.busy} onClick={onClose}>
                {t("common.close")}
              </Button>
            </div>
          </div>
        )
      )}
    </section>
  );
}

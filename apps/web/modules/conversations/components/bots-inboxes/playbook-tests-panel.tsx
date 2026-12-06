"use client";

import { Button } from "@hexta/ui";
import { ConflictBanner, Notice, StatusChip } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { useBotTests } from "../../hooks/use-bot-tests";
import type { BotPlaybook, PlaybookRule } from "../../services/bot-playbooks";
import { PlaybookResultCard } from "./playbook-result-card";
import { PlaybookTestForm } from "./playbook-test-form";

interface Props {
  tenantID: string;
  botID: string;
  playbook: BotPlaybook;
  rules: PlaybookRule[];
  isOwner: boolean;
  onTested: () => void;
}

/** The bot's test cases (owner decision B7): run on the draft or the published playbook; passing is recorded. */
export function PlaybookTestsPanel({ tenantID, botID, playbook, rules, isOwner, onTested }: Props) {
  const t = useT();
  const state = useBotTests(tenantID, botID, onTested);
  const editing = state.editing;
  const tested = (hash: string | undefined) => !!hash && playbook.tests_content_hash === hash;
  const busy = state.busy || state.running;
  return (
    <section aria-labelledby="tests-title" className="space-y-3 rounded-lg border border-border p-3">
      <div className="flex flex-wrap items-center gap-2">
        <h4 id="tests-title" className="text-sm font-semibold">
          {t("botsInboxes.playbook.tests.title")}
        </h4>
        {playbook.active && (
          <StatusChip tone={tested(playbook.active.content_hash) ? "success" : "warning"}>
            {tested(playbook.active.content_hash) ? t("botsInboxes.playbook.tests.activePassed") : t("botsInboxes.playbook.tests.activeNotTested")}
          </StatusChip>
        )}
        {playbook.draft && tested(playbook.draft.content_hash) && <StatusChip tone="success">{t("botsInboxes.playbook.tests.draftPassed")}</StatusChip>}
      </div>
      <p className="text-xs text-muted">{t("botsInboxes.playbook.tests.hint")}</p>
      {state.conflict ? (
        <ConflictBanner message={t("botsInboxes.playbook.tests.conflict")} actionLabel={t("replyMode.reload")} onReload={state.reload} />
      ) : (
        <Notice error={state.error} success="" />
      )}
      {state.loading && state.items.length === 0 ? (
        <p role="status" className="text-sm text-muted">
          {t("common.loading")}
        </p>
      ) : (
        <ul className="divide-y divide-border rounded-lg border border-border">
          {state.items.length === 0 && <li className="p-3 text-sm text-muted">{t("botsInboxes.playbook.tests.empty")}</li>}
          {state.items.map((test) => {
            const result = state.run?.results.find((item) => item.case_id === test.id);
            return (
              <li key={test.id} className="space-y-2 p-3 text-sm">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="flex flex-wrap items-center gap-2 font-medium">
                    {test.name}
                    {result && <StatusChip tone={result.passed ? "success" : "danger"}>{result.passed ? t("botsInboxes.playbook.tests.pass") : t("botsInboxes.playbook.tests.fail")}</StatusChip>}
                  </span>
                  {isOwner && !editing && (
                    <span className="flex gap-2">
                      <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => state.openEdit(test)}>
                        {t("botsInboxes.edit")}
                      </Button>
                      <Button type="button" variant="outline" size="sm" disabled={busy} onClick={() => void state.remove(test)}>
                        {t("botsInboxes.playbook.tests.delete")}
                      </Button>
                    </span>
                  )}
                </div>
                <p className="text-xs text-muted">{test.content.message}</p>
                {result && !result.passed && (
                  <ul className="list-disc pl-5 text-xs text-error">
                    {result.failures.map((failure) => (
                      <li key={failure}>{failure}</li>
                    ))}
                  </ul>
                )}
                {result && <PlaybookResultCard result={result.result} />}
              </li>
            );
          })}
        </ul>
      )}
      {editing && (
        <PlaybookTestForm
          name={editing.name}
          content={editing.content}
          rules={rules}
          problem={state.problem}
          busy={state.busy}
          onChange={state.change}
          onSave={() => void state.save()}
          onCancel={state.close}
        />
      )}
      {isOwner && !editing && (
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="outline" size="sm" disabled={busy || state.items.length >= 10} onClick={state.openNew}>
            {t("botsInboxes.playbook.tests.add")}
          </Button>
          <Button type="button" size="sm" disabled={busy || state.items.length === 0 || !playbook.draft} onClick={() => void state.runAll("draft")}>
            {state.running ? t("botsInboxes.playbook.tests.running") : t("botsInboxes.playbook.tests.runDraft")}
          </Button>
          {playbook.active && (
            <Button type="button" size="sm" disabled={busy || state.items.length === 0} onClick={() => void state.runAll("active")}>
              {t("botsInboxes.playbook.tests.runActive")}
            </Button>
          )}
        </div>
      )}
      {state.run && (
        <p role="status" className="text-sm font-medium">
          {state.run.passed ? t("botsInboxes.playbook.tests.allPassed") : t("botsInboxes.playbook.tests.someFailed")}
        </p>
      )}
    </section>
  );
}

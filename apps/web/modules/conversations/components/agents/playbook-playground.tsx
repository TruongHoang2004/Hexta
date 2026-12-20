"use client";

import { Button, Input } from "@hexta/ui";
import { Field, Notice, Picker } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { useBotPlayground } from "../../hooks/use-bot-playground";
import type { Which } from "../../services/bot-tests";
import { PlaybookConversationField } from "./playbook-conversation-field";
import { PlaybookResultCard } from "./playbook-result-card";

/** Owner playground: try a message on the draft or the published playbook; nothing is sent to a customer. */
export function PlaybookPlayground({ tenantID, botID, hasActive }: { tenantID: string; botID: string; hasActive: boolean }) {
  const t = useT();
  const state = useBotPlayground(tenantID, botID);
  return (
    <section aria-labelledby="playground-title" className="space-y-3 rounded-lg border border-border p-3">
      <h4 id="playground-title" className="text-sm font-semibold">
        {t("agents.playbook.play.title")}
      </h4>
      <p className="text-xs text-muted">{t("agents.playbook.play.hint")}</p>
      <Field title={t("agents.playbook.play.version")}>
        <Picker
          aria-label={t("agents.playbook.play.version")}
          options={[
            { value: "draft", label: t("agents.playbook.play.draft") },
            ...(hasActive ? [{ value: "active", label: t("agents.playbook.play.active") }] : []),
          ]}
          value={state.which}
          disabled={state.busy}
          onChange={(value) => state.edit({ which: (value === "active" ? "active" : "draft") as Which })}
        />
      </Field>
      <PlaybookConversationField turns={state.conversation} readOnly={state.busy} onChange={(conversation) => state.edit({ conversation })} />
      <Field title={t("agents.playbook.play.message")}>
        <Input aria-label={t("agents.playbook.play.message")} value={state.message} maxLength={1000} disabled={state.busy} onChange={(e) => state.edit({ message: e.target.value })} />
      </Field>
      <Button type="button" disabled={!state.canRun} onClick={() => void state.run()}>
        {state.busy ? t("agents.playbook.play.running") : t("agents.playbook.play.run")}
      </Button>
      <Notice error={state.error} success="" />
      {state.result && <PlaybookResultCard result={state.result} />}
    </section>
  );
}

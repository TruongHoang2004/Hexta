"use client";

import { StatusChip } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { PlaygroundResult } from "../../services/bot-tests";

/** What the bot would do for a sample message: route, text, intent, review and the rules that applied. */
export function PlaybookResultCard({ result }: { result: PlaygroundResult }) {
  const t = useT();
  return (
    <div role="status" className="space-y-2 rounded-lg border border-border bg-background p-3 text-sm">
      <div className="flex flex-wrap items-center gap-1.5">
        <StatusChip tone={result.route === "handoff" ? "warning" : "success"}>{t(`agents.playbook.route.${result.route}`)}</StatusChip>
        {result.customer_intent && <StatusChip tone="neutral">{t(`desk.intent.${result.customer_intent}`)}</StatusChip>}
        {result.requires_review && <StatusChip tone="warning">{t("agents.playbook.play.review")}</StatusChip>}
        {result.simulated && <StatusChip tone="neutral">{t("agents.playbook.play.simulated")}</StatusChip>}
      </div>
      {result.text ? (
        <p className="whitespace-pre-wrap break-words">{result.text}</p>
      ) : (
        <p className="text-muted">{t("agents.playbook.play.noText")}</p>
      )}
      <p className="text-xs text-muted">
        {t("agents.playbook.play.reason", { reason: result.handoff_reason ? `${result.reason} (${result.handoff_reason})` : result.reason })}
        {" · "}
        {result.rules.length ? t("agents.playbook.play.rules", { rules: result.rules.join(", ") }) : t("agents.playbook.play.noRules")}
      </p>
    </div>
  );
}

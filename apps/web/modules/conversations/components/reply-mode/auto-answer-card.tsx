"use client";

import { useState } from "react";
import { Badge, Button } from "@hexta/ui";
import { ConfirmDialog } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { ReplySettings } from "../../services/reply-mode";

const percent = (value: number) => `${Math.round(value * 100)}%`;

/**
 * Auto-send › AI answers (owner decision 2026-11-30): the owner may let the bot send AI-written answers itself once
 * staff review of those answers meets the readiness bar. Shown only in auto_send mode.
 */
export function AutoAnswerCard({
  settings,
  isOwner,
  saving,
  onSave,
}: {
  settings: ReplySettings;
  isOwner: boolean;
  saving: boolean;
  onSave: (on: boolean) => Promise<boolean>;
}) {
  const t = useT();
  const [confirming, setConfirming] = useState<boolean | null>(null);
  const r = settings.ai_answers;
  const on = settings.auto_send_answers;
  const canEnable = r.ready && !on;

  return (
    <section aria-labelledby="auto-answer-title" className="space-y-3 rounded-xl border border-border bg-surface p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 id="auto-answer-title" className="font-semibold">
          {t("replyMode.answers.title")}
        </h3>
        <Badge tone={on ? "success" : "neutral"}>{on ? t("replyMode.answers.on") : t("replyMode.answers.off")}</Badge>
      </div>
      <p className="text-sm text-muted">{t("replyMode.answers.body")}</p>
      <dl className="grid gap-2 text-sm sm:grid-cols-3">
        <div>
          <dt className="text-muted">{t("replyMode.answers.reviewed", { days: r.window_days })}</dt>
          <dd className="font-medium">
            {r.reviewed} / {r.min_reviewed}
          </dd>
        </div>
        <div>
          <dt className="text-muted">{t("replyMode.answers.acceptRate")}</dt>
          <dd className="font-medium">
            {percent(r.accept_rate)} / {percent(r.min_accept_rate)}
          </dd>
        </div>
        <div>
          <dt className="text-muted">{t("replyMode.answers.sentToday")}</dt>
          <dd className="font-medium">
            {r.auto_sent_24h} / {r.daily_limit}
          </dd>
        </div>
      </dl>
      <p role="status" className="text-sm">
        {r.ready ? t("replyMode.answers.ready") : t("replyMode.answers.notReady", { reviewed: r.min_reviewed, rate: percent(r.min_accept_rate) })}
      </p>
      <p className="text-xs text-muted">
        {t("replyMode.answers.gates", { confidence: percent(r.min_confidence), probability: percent(r.min_route_probability) })}
      </p>
      {isOwner && (
        <div>
          {on ? (
            <Button variant="outline" disabled={saving} onClick={() => setConfirming(false)}>
              {t("replyMode.answers.disable")}
            </Button>
          ) : (
            <Button disabled={saving || !canEnable} onClick={() => setConfirming(true)}>
              {t("replyMode.answers.enable")}
            </Button>
          )}
        </div>
      )}
      <ConfirmDialog
        open={confirming !== null}
        title={confirming ? t("replyMode.answers.confirmOn.title") : t("replyMode.answers.confirmOff.title")}
        confirmLabel={confirming ? t("replyMode.answers.confirmOn.action") : t("replyMode.answers.confirmOff.action")}
        cancelLabel={t("common.cancel")}
        busy={saving}
        onCancel={() => setConfirming(null)}
        onConfirm={() => {
          if (confirming === null) return;
          void onSave(confirming).then(() => setConfirming(null));
        }}
      >
        <p>{confirming ? t("replyMode.answers.confirmOn.body") : t("replyMode.answers.confirmOff.body")}</p>
      </ConfirmDialog>
    </section>
  );
}

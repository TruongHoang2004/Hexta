"use client";

import { useState } from "react";
import { Badge, Button } from "@hexta/ui";
import { ConfirmDialog } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { MessageKey } from "@/lib/i18n/translate";
import type { AutoAnswerKind, ReplySettings } from "../../services/reply-mode";

const percent = (value: number) => `${Math.round(value * 100)}%`;

/**
 * Auto-send › AI answers: the owner may let the bot send AI answers itself once staff review of those answers meets
 * the readiness bar. kind "answers" is the price template (owner decision 2026-11-30); "written" is the bot's own
 * written answers (2026-12-04). Shown only in auto_send mode.
 */
export function AutoAnswerCard({
  kind,
  settings,
  isOwner,
  saving,
  onSave,
}: {
  kind: AutoAnswerKind;
  settings: ReplySettings;
  isOwner: boolean;
  saving: boolean;
  onSave: (kind: AutoAnswerKind, on: boolean) => Promise<boolean>;
}) {
  const t = useT();
  const [confirming, setConfirming] = useState<boolean | null>(null);
  const r = settings.ai_answers;
  const on = kind === "written" ? settings.auto_send_written_answers : settings.auto_send_answers;
  // Both kinds share the same message shape (replyMode.answers and replyMode.written).
  const key = (name: string) => `replyMode.${kind}.${name}` as MessageKey;
  const titleID = `auto-answer-${kind}-title`;
  const canEnable = r.ready && !on;

  return (
    <section aria-labelledby={titleID} className="space-y-3 rounded-xl border border-border bg-surface p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 id={titleID} className="font-semibold">
          {t(key("title"))}
        </h3>
        <Badge tone={on ? "success" : "neutral"}>{on ? t(key("on")) : t(key("off"))}</Badge>
      </div>
      <p className="text-sm text-muted">{t(key("body"))}</p>
      <dl className="grid gap-2 text-sm sm:grid-cols-3">
        <div>
          <dt className="text-muted">{t(key("reviewed"), { days: r.window_days })}</dt>
          <dd className="font-medium">
            {r.reviewed} / {r.min_reviewed}
          </dd>
        </div>
        <div>
          <dt className="text-muted">{t(key("acceptRate"))}</dt>
          <dd className="font-medium">
            {percent(r.accept_rate)} / {percent(r.min_accept_rate)}
          </dd>
        </div>
        <div>
          <dt className="text-muted">{t(key("sentToday"))}</dt>
          <dd className="font-medium">
            {r.auto_sent_24h} / {r.daily_limit}
          </dd>
        </div>
      </dl>
      <p role="status" className="text-sm">
        {r.ready ? t(key("ready")) : t(key("notReady"), { reviewed: r.min_reviewed, rate: percent(r.min_accept_rate) })}
      </p>
      <p className="text-xs text-muted">
        {t(key("gates"), { confidence: percent(r.min_confidence), probability: percent(r.min_route_probability) })}
      </p>
      {isOwner && (
        <div>
          {on ? (
            <Button variant="outline" disabled={saving} onClick={() => setConfirming(false)}>
              {t(key("disable"))}
            </Button>
          ) : (
            <Button disabled={saving || !canEnable} onClick={() => setConfirming(true)}>
              {t(key("enable"))}
            </Button>
          )}
        </div>
      )}
      <ConfirmDialog
        open={confirming !== null}
        title={confirming ? t(key("confirmOn.title")) : t(key("confirmOff.title"))}
        confirmLabel={confirming ? t(key("confirmOn.action")) : t(key("confirmOff.action"))}
        cancelLabel={t("common.cancel")}
        busy={saving}
        onCancel={() => setConfirming(null)}
        onConfirm={() => {
          if (confirming === null) return;
          void onSave(kind, confirming).then(() => setConfirming(null));
        }}
      >
        <p>{confirming ? t(key("confirmOn.body")) : t(key("confirmOff.body"))}</p>
      </ConfirmDialog>
    </section>
  );
}

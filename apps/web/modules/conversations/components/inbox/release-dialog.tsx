"use client";

import { useState } from "react";
import { ConfirmDialog } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { handoffReasons, type HandoffReason } from "../../types";

/**
 * Confirms releasing a member's session to the agent's team, with a reason: the session closes and the conversation
 * waits for a member of `teamName` to take it.
 */
export function ReleaseDialog({
  open,
  busy,
  teamName,
  onCancel,
  onConfirm,
}: {
  open: boolean;
  busy: boolean;
  /** The team the conversation will wait for; "" while unknown. */
  teamName: string;
  onCancel: () => void;
  onConfirm: (reason: HandoffReason) => void;
}) {
  const t = useT();
  const [reason, setReason] = useState<HandoffReason>("staff_handoff");
  return (
    <ConfirmDialog
      open={open}
      title={t("desk.releaseDialog.title")}
      confirmLabel={t("desk.releaseDialog.confirm")}
      cancelLabel={t("common.cancel")}
      busy={busy}
      onCancel={onCancel}
      onConfirm={() => onConfirm(reason)}
    >
      <p>{teamName ? t("desk.releaseDialog.bodyTeam", { team: teamName }) : t("desk.releaseDialog.body")}</p>
      <fieldset className="space-y-1">
        <legend className="mb-1 font-medium">{t("desk.releaseDialog.reasonLegend")}</legend>
        {handoffReasons.map((code) => (
          <label key={code} className="flex min-h-9 items-center gap-2">
            <input
              type="radio"
              name="release-reason"
              value={code}
              checked={reason === code}
              onChange={() => setReason(code)}
            />
            {t(`desk.reasons.${code}`)}
          </label>
        ))}
      </fieldset>
    </ConfirmDialog>
  );
}

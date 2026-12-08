"use client";

import { ConfirmDialog } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { PostAction } from "../types";

interface Props {
  action?: PostAction;
  busy: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

/** Explains what an irreversible post action does before doing it. */
export function PostConfirm({ action, busy, onConfirm, onCancel }: Props) {
  const t = useT();
  const key = action === "publish" || action === "cancel" || action === "reject" || action === "resolvePublished" || action === "resolveMissing" ? action : null;
  return (
    <ConfirmDialog
      open={!!key}
      title={key ? t(`posts.actions.${key}`) : ""}
      confirmLabel={key ? t(`posts.actions.${key}`) : ""}
      cancelLabel={t("common.close")}
      busy={busy}
      onConfirm={onConfirm}
      onCancel={onCancel}
    >
      <p>{key ? t(`posts.confirm.${key}`) : ""}</p>
    </ConfirmDialog>
  );
}

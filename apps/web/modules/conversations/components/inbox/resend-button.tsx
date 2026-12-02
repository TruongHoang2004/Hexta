"use client";

import { RotateCw } from "lucide-react";
import { useT } from "@/lib/i18n/provider";

/** Link-style action under a failed reply that sends it again. */
export function ResendButton({ busy, disabled, onResend }: { busy: boolean; disabled: boolean; onResend: () => void }) {
  const t = useT();
  return (
    <button
      type="button"
      className="inline-flex items-center gap-1 font-medium text-primary hover:underline disabled:pointer-events-none disabled:opacity-60"
      disabled={busy || disabled}
      onClick={onResend}
    >
      <RotateCw aria-hidden="true" className={`size-3.5 ${busy ? "animate-spin" : ""}`} />
      {busy ? t("desk.delivery.resending") : t("desk.delivery.resend")}
    </button>
  );
}

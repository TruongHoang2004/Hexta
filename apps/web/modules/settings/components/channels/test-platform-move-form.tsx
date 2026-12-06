"use client";

import { useState } from "react";
import { Field, buttonClass, secondaryClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import type { ChannelConnection } from "../../types";
import { connectionName, isTestPlatformURL } from "../../utils";
import { TestPlatformURLInput } from "./test-platform-url-input";

interface Props {
  row: ChannelConnection;
  busy: string;
  onMove: (url: string) => Promise<unknown>;
  onCancel: () => void;
}

/** Move a test platform connection to a new URL (for example a restarted tunnel); the bot stays the same. */
export function TestPlatformMoveForm({ row, busy, onMove, onCancel }: Props) {
  const t = useT();
  const [url, setURL] = useState("");
  const id = `move-${row.id}`;
  const valid = isTestPlatformURL(url);
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        if (busy || !valid) return;
        void onMove(url.trim());
      }}
      className="space-y-2 rounded-lg border border-border p-3"
    >
      <Field title={t("channels.testplatform.newURL", { name: connectionName(row) })}>
        <TestPlatformURLInput id={id} value={url} disabled={!!busy} onChange={setURL} />
      </Field>
      <p id={`${id}-help`} className="text-xs text-muted">
        {t("channels.testplatform.moveHelp")}
      </p>
      <div className="flex gap-2">
        <button className={buttonClass} disabled={!!busy || !valid}>
          {busy === row.id ? t("channels.testplatform.moving") : t("channels.testplatform.saveURL")}
        </button>
        <button type="button" className={secondaryClass} disabled={!!busy} onClick={onCancel}>
          {t("channels.cancel")}
        </button>
      </div>
    </form>
  );
}

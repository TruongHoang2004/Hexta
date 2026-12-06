"use client";

import { useState } from "react";
import { Field, buttonClass } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { isTestPlatformURL } from "../../utils";
import { TestPlatformURLInput } from "./test-platform-url-input";

interface Props {
  busy: string;
  onConnect: (url: string) => Promise<unknown>;
}

/** Owner form to connect the test platform by its URL; the connector generates the bot token. */
export function TestPlatformConnectForm({ busy, onConnect }: Props) {
  const t = useT();
  const [url, setURL] = useState("");
  const valid = isTestPlatformURL(url);
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        if (busy || !valid) return;
        void onConnect(url.trim());
      }}
      className="space-y-2"
    >
      <Field title={t("channels.testplatform.url")}>
        <TestPlatformURLInput id="testplatform-url" value={url} disabled={!!busy} onChange={setURL} />
      </Field>
      <p id="testplatform-url-help" className="text-xs text-muted">
        {t("channels.testplatform.urlHelp")}
      </p>
      <button className={buttonClass} disabled={!!busy || !valid}>
        {busy === "connect" ? t("channels.testplatform.connecting") : t("channels.testplatform.connect")}
      </button>
    </form>
  );
}

"use client";

import { FlaskConical, TestTube } from "lucide-react";
import { useT } from "@/lib/i18n/provider";
import type { Conversation } from "../../services/messaging";
import { MessengerIcon } from "./messenger-icon";
import { TelegramIcon } from "./telegram-icon";

/**
 * The channel a conversation came from, as its brand icon. It is labelled ("Facebook Messenger", "Telegram",
 * "Test platform", "Simulated") unless `decorative`, which the caller uses when the same label is already visible
 * next to it.
 */
export function PlatformIcon({
  source,
  className = "size-4",
  decorative = false,
}: {
  source: Conversation["source"];
  className?: string;
  decorative?: boolean;
}) {
  const t = useT();
  const icon =
    source === "facebook" ? (
      <MessengerIcon className="size-full" />
    ) : source === "telegram" ? (
      <TelegramIcon className="size-full" />
    ) : source === "testplatform" ? (
      <TestTube aria-hidden="true" className="size-full text-muted" />
    ) : (
      <FlaskConical aria-hidden="true" className="size-full text-muted" />
    );
  if (decorative) {
    return (
      <span aria-hidden="true" className={`inline-block shrink-0 ${className}`}>
        {icon}
      </span>
    );
  }
  const label = t(`desk.sources.${source}`);
  return (
    <span role="img" aria-label={label} title={label} className={`inline-block shrink-0 ${className}`}>
      {icon}
    </span>
  );
}

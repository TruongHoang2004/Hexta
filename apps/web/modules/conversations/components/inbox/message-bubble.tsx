"use client";

import { useLocale, useT } from "@/lib/i18n/provider";
import { platformLabel, type ChannelPlatform } from "@/modules/settings";
import { botActorID, type MessagingMessage } from "../../services/messaging";
import { DeliveryStatus } from "./delivery-status";
import { MessageContent } from "./message-content";
import { ResendButton } from "./resend-button";

/**
 * One message in the history, chat style: the customer's on the left, staff and bot replies on the right. Only bot
 * replies carry a sender label (staff and bot share the right side); time and delivery state sit under the bubble.
 * Media without text is shown without a coloured bubble around it.
 */
export function MessageBubble({
  message,
  platform,
  onMediaError,
  resend,
}: {
  message: MessagingMessage;
  platform: ChannelPlatform | null;
  onMediaError: (mediaID: string) => void;
  /** Present when this failed reply may be sent again. */
  resend?: { busy: boolean; disabled: boolean; onResend: () => void };
}) {
  const t = useT();
  const locale = useLocale();
  const outbound = message.direction === "outbound";
  const bot = outbound && message.actor_id === botActorID;
  const channel = platform ? platformLabel[platform] : "";
  const mediaOnly = message.content_type === "media" && !message.body.trim();
  const tone = !outbound
    ? "rounded-bl-sm border border-border bg-surface"
    : bot
      ? "rounded-br-sm bg-primary/10"
      : "rounded-br-sm bg-primary text-primary-foreground [&_a]:text-primary-foreground";
  const created = new Date(message.created_at);
  const showStatus = outbound || message.status === "simulated";
  return (
    <li className={`flex flex-col ${outbound ? "items-end" : "items-start"}`}>
      {bot && (
        <span className="mb-0.5 px-1 text-xs text-muted">
          {message.status === "channel" ? t("desk.sender.bot", { channel }) : t("desk.sender.botSimulated")}
        </span>
      )}
      <div
        className={`max-w-[85%] text-sm break-words sm:max-w-[70%] [&>p:first-child]:mt-0 ${
          mediaOnly ? "" : `rounded-2xl px-3.5 py-2 ${tone}`
        }`}
      >
        <MessageContent message={message} platform={platform} onMediaError={onMediaError} />
      </div>
      <p
        className={`mt-0.5 flex max-w-[85%] flex-wrap gap-x-1 px-1 text-xs text-muted sm:max-w-[70%] ${
          outbound ? "justify-end text-right" : ""
        }`}
      >
        <time dateTime={message.created_at} title={created.toLocaleString(locale)}>
          {created.toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" })}
        </time>
        {showStatus && (
          <>
            <span aria-hidden="true">·</span>
            <DeliveryStatus message={message} platform={platform} />
          </>
        )}
        {resend && (
          <>
            <span aria-hidden="true">·</span>
            <ResendButton {...resend} />
          </>
        )}
      </p>
    </li>
  );
}

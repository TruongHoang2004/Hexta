"use client";

import { AlertCircle, CheckCheck, Clock } from "lucide-react";
import { StatusChip } from "@/components/primitives";
import { useT } from "@/lib/i18n/provider";
import { platformLabel, type ChannelPlatform } from "@/modules/settings";
import type { MessagingMessage } from "../../services/messaging";
import { deliveryReasons, type DeliveryReason } from "../../types";
import { isOneOf } from "../../utils";

/**
 * Whether a message reached the customer's channel, shown in the small line under the bubble. Received messages
 * show nothing (the time is enough); a sent message shows a short "Sent" whose title names the channel; failures and
 * unknown outcomes keep their full explanation because the staff must act on them.
 */
export function DeliveryStatus({
  message,
  platform,
}: {
  message: MessagingMessage;
  platform: ChannelPlatform | null;
}) {
  const t = useT();
  if (message.status === "simulated" || !platform) return <span>{t("desk.delivery.simulated")}</span>;
  const channel = platformLabel[platform];
  if (message.status === "received") return null;
  switch (message.delivery_status) {
    case "sent":
      return (
        <span className="inline-flex items-center gap-1 text-success" title={t("desk.delivery.sent", { channel })}>
          <CheckCheck aria-hidden="true" className="size-3.5" />
          {t("desk.delivery.sentShort")}
        </span>
      );
    case "failed": {
      const reason = message.delivery_error_reason;
      return (
        <span role="note" className="inline-flex items-start gap-1 text-error">
          <AlertCircle aria-hidden="true" className="mt-px size-3.5 shrink-0" />
          {isOneOf<DeliveryReason>(deliveryReasons, reason)
            ? t(`desk.delivery.reasons.${reason}`, { channel })
            : t("desk.delivery.failed", { channel })}
        </span>
      );
    }
    case "unknown":
      return (
        <span role="note" className="block space-y-1">
          <StatusChip tone="warning">{t("desk.delivery.unknownChip")}</StatusChip>
          <span className="block">
            {t("desk.delivery.unknown", {
              channel,
              place:
                platform === "telegram"
                  ? t("desk.delivery.placeTelegram")
                  : platform === "testplatform"
                    ? t("desk.delivery.placeTestPlatform")
                    : t("desk.delivery.placeFacebook"),
            })}
          </span>
        </span>
      );
    default:
      return (
        <span className="inline-flex items-center gap-1" title={t("desk.delivery.sending")}>
          <Clock aria-hidden="true" className="size-3.5" />
          {t("desk.delivery.sendingShort")}
        </span>
      );
  }
}

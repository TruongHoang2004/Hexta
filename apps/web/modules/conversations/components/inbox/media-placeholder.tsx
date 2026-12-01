"use client";

import { useT } from "@/lib/i18n/provider";
import { platformLabel, type ChannelPlatform } from "@/modules/settings";
import { mediaKindName } from "../../utils";

/** Names the attachments the desk cannot show and points to the original channel. */
export function MediaPlaceholder({ kinds, platform }: { kinds: string[]; platform: ChannelPlatform | null }) {
  const t = useT();
  const names = kinds.length ? kinds.map((kind) => mediaKindName(t, kind)).join(", ") : t("desk.media.attachment");
  return (
    <p className="mt-1 rounded-lg border border-dashed border-border p-2 text-sm text-muted">
      {t("desk.media.placeholder", {
        kinds: names,
        channel: platform ? platformLabel[platform] : t("desk.media.theChannel"),
      })}
    </p>
  );
}

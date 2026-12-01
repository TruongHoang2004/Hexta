"use client";

import type { Conversation } from "../../services/messaging";
import { ContactAvatar } from "./contact-avatar";
import { PlatformIcon } from "./platform-icon";

/** The customer's photo (or initial) with a badge of the channel the conversation came from; the badge is labelled. */
export function CustomerAvatar({
  name,
  avatarURL,
  source,
  size = "md",
}: {
  name: string;
  /** Presigned profile photo; the initial shows when absent or broken. */
  avatarURL?: string;
  source: Conversation["source"];
  size?: "md" | "lg";
}) {
  return (
    <span className="relative shrink-0">
      <ContactAvatar name={name} avatarURL={avatarURL} className={size === "lg" ? "size-10" : "size-9"} />
      <span className="absolute -right-1 -bottom-1 grid size-[18px] place-items-center rounded-full bg-surface p-px ring-2 ring-surface">
        <PlatformIcon source={source} className="size-4" />
      </span>
    </span>
  );
}

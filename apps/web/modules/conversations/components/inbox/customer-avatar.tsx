"use client";

import type { Conversation } from "../../services/messaging";
import { initialOf } from "../../utils";
import { PlatformIcon } from "./platform-icon";

/** The customer's initial with a badge of the channel the conversation came from; the badge is labelled. */
export function CustomerAvatar({
  name,
  source,
  size = "md",
}: {
  name: string;
  source: Conversation["source"];
  size?: "md" | "lg";
}) {
  return (
    <span className="relative shrink-0">
      <span
        aria-hidden="true"
        className={`grid place-items-center rounded-full bg-primary/90 text-sm font-bold text-white ${size === "lg" ? "size-10" : "size-9"}`}
      >
        {initialOf(name)}
      </span>
      <span className="absolute -right-1 -bottom-1 grid size-[18px] place-items-center rounded-full bg-surface p-px ring-2 ring-surface">
        <PlatformIcon source={source} className="size-4" />
      </span>
    </span>
  );
}

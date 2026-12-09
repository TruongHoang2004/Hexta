"use client";

import { useState } from "react";
import { initialOf } from "../../utils";

/**
 * The contact's profile photo, or their initial when there is none or it fails to load (for example once the
 * presigned URL expired). Decorative: the name is always shown next to it.
 */
export function ContactAvatar({ name, avatarURL, className }: { name: string; avatarURL?: string; className: string }) {
  // The failed URL, so a new URL from a later read is tried again.
  const [failedURL, setFailedURL] = useState("");
  if (avatarURL && avatarURL !== failedURL) {
    return (
      // eslint-disable-next-line @next/next/no-img-element -- short-lived presigned URL on an external host
      <img
        src={avatarURL}
        alt=""
        aria-hidden="true"
        loading="lazy"
        decoding="async"
        className={`block rounded-full bg-primary/10 object-cover ${className}`}
        onError={() => setFailedURL(avatarURL)}
      />
    );
  }
  return (
    <span
      aria-hidden="true"
      className={`grid place-items-center rounded-full bg-primary/90 text-sm font-bold text-primary-foreground ${className}`}
    >
      {initialOf(name)}
    </span>
  );
}
